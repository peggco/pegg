package dev.pegg.intellij.chat

import com.intellij.openapi.project.Project
import dev.pegg.intellij.acp.ChatItem
import dev.pegg.intellij.acp.ChatState
import dev.pegg.intellij.acp.SlashCommand
import dev.pegg.intellij.binary.BinaryManager
import dev.pegg.intellij.settings.PeggSettings
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import java.lang.reflect.Proxy
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ChatControllerCommandTest {

    private fun meta(
        allowIdle: Boolean = true,
        allowRunning: Boolean = true,
        requiresSession: Boolean = true,
    ): JsonObject = buildJsonObject {
        put("com.pegg/command", true)
        put("com.pegg/source", "builtin")
        put("com.pegg/requiresSession", requiresSession)
        put("com.pegg/allowIdle", allowIdle)
        put("com.pegg/allowRunning", allowRunning)
    }

    private fun renameCommand(meta: JsonObject = meta()): SlashCommand =
        SlashCommand("rename", "Rename the session", meta)

    private fun usageCommand(meta: JsonObject = meta()): SlashCommand =
        SlashCommand("usage", "Show token usage", meta)

    private fun copyCommand(meta: JsonObject = meta()): SlashCommand =
        SlashCommand("copy", "Copy the last assistant outputs", meta)

    private fun usagePayload() = buildJsonObject {
        put("output", "Usage · test-provider/test-model")
        put(
            "usage",
            buildJsonObject {
                put("provider", "test-provider")
                put("model", "test-model")
                put("inputTokens", 1200)
                put("outputTokens", 800)
                put("totalTokens", 2000)
                put("cost", 0.0123)
                put("contextUsed", 2000)
                put("contextWindow", 10000)
                put("contextPercent", 20.0)
            },
        )
    }

    private class Harness(
        val controller: ChatController,
        val scope: CoroutineScope,
        val calls: MutableList<Pair<String, JsonElement?>>,
    ) : AutoCloseable {
        override fun close() {
            controller.dispose()
            scope.cancel()
        }
    }

    private fun harness(
        commands: List<SlashCommand>,
        running: Boolean = false,
        acpSessionId: String? = "acp-1",
        copyText: (String) -> Unit = {},
        handler: suspend (String, JsonElement?, Long) -> JsonElement,
    ): Harness {
        val project = dummyProject()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val calls = mutableListOf<Pair<String, JsonElement?>>()
        val controller = ChatController(
            project,
            BinaryManager(project),
            scope,
            ChatControllerSeams(
                root = { "/tmp" },
                trusted = { true },
                settings = { PeggSettings.State() },
                storedSessionId = { null },
                saveStoredSession = { _, _ -> },
                ensureBinary = { "" },
                prepareBinary = { block -> block() },
                invalidateBinary = {},
                activeContext = { "" },
                applicationActive = { true },
                notifyCompletion = {},
                request = { method, params, timeout ->
                    calls.add(method to params)
                    handler(method, params, timeout)
                },
                copyText = copyText,
            ),
        )
        controller.setField("started", true)
        controller.setField(
            "state",
            ChatState(
                acpSessionId = acpSessionId,
                peggSessionId = if (acpSessionId != null) "pegg-1" else null,
                connected = true,
                running = running,
                commands = commands.toMutableList(),
            ),
        )
        return Harness(controller, scope, calls)
    }

    @Test
    fun `runCommand sends _pegg command and records title and info notice`() = runBlocking {
        val harness = harness(listOf(renameCommand())) { _, _, _ ->
            buildJsonObject {
                put("output", "Session renamed to New title")
                put("title", "New title")
            }
        }
        harness.use {
            val result = harness.controller.runCommand("rename", "New title")
            assertNotNull(result)
            assertEquals("New title", result.title)
            assertEquals("Session renamed to New title", result.output)
            assertEquals(listOf("_pegg/command"), harness.calls.map { it.first })
            val params = harness.calls.single().second as JsonObject
            assertEquals("acp-1", params["sessionId"]?.jsonPrimitive?.contentOrNull)
            assertEquals("rename", params["name"]?.jsonPrimitive?.contentOrNull)
            assertEquals("New title", params["args"]?.jsonPrimitive?.contentOrNull)

            val snapshot = harness.controller.snapshotState()
            assertEquals("New title", snapshot.title)
            val notice = snapshot.items.last() as ChatItem.Notice
            assertEquals("info", notice.level)
            assertEquals("Session renamed to New title", notice.text)
        }
    }

    @Test
    fun `runCommand adds an ephemeral usage card from a structured result`() = runBlocking {
        val harness = harness(listOf(usageCommand())) { _, _, _ -> usagePayload() }
        harness.use {
            val result = harness.controller.runCommand("usage", "")
            assertNotNull(result)
            assertNotNull(result.usage)
            val snapshot = harness.controller.snapshotState()
            val card = snapshot.items.last() as ChatItem.Usage
            assertEquals("test-provider", card.usage.provider)
            assertEquals("test-model", card.usage.model)
            assertEquals(1200, card.usage.inputTokens)
            assertEquals(800, card.usage.outputTokens)
            assertEquals(2000, card.usage.totalTokens)
            assertEquals(0.0123, card.usage.cost)
            assertEquals(2000, card.usage.contextUsed)
            assertEquals(10000, card.usage.contextWindow)
            assertEquals(20.0, card.usage.contextPercent)
            assertTrue(snapshot.items.none { it is ChatItem.Notice })

            harness.controller.runCommand("usage", "")
            val after = harness.controller.snapshotState()
            assertEquals(1, after.items.count { it is ChatItem.Usage })
        }
    }

    @Test
    fun `runCommand copies result text and adds info notice`() = runBlocking {
        val copied = mutableListOf<String>()
        val harness = harness(
            listOf(copyCommand()),
            copyText = { copied.add(it) },
        ) { _, _, _ ->
            buildJsonObject {
                put("output", "Copied 2 assistant messages")
                put("copy", "first\nsecond")
            }
        }
        harness.use {
            val result = harness.controller.runCommand("copy", "2")
            assertNotNull(result)
            assertEquals("first\nsecond", result.copy)
            assertEquals(listOf("first\nsecond"), copied)
            val snapshot = harness.controller.snapshotState()
            val notice = snapshot.items.last() as ChatItem.Notice
            assertEquals("info", notice.level)
            assertEquals("Copied 2 assistant messages", notice.text)
        }
    }

    @Test
    fun `runCommand records an error notice when the RPC fails`() = runBlocking {
        val harness = harness(listOf(renameCommand())) { _, _, _ ->
            throw IllegalStateException("rename requires an active session")
        }
        harness.use {
            val result = harness.controller.runCommand("rename", "New title")
            assertNull(result)
            val snapshot = harness.controller.snapshotState()
            assertEquals("New session", snapshot.title)
            val notice = snapshot.items.last() as ChatItem.Notice
            assertEquals("error", notice.level)
            assertEquals("rename requires an active session", notice.text)
        }
    }

    @Test
    fun `sendPrompt intercepts commands without queueing or adding a user message`() = runBlocking {
        val harness = harness(listOf(renameCommand()), running = true) { _, _, _ ->
            buildJsonObject {
                put("output", "Session renamed to While running")
                put("title", "While running")
            }
        }
        harness.use {
            harness.controller.sendPrompt(
                "/rename While running",
                context = "",
                includeActiveContext = false,
            )
            assertEquals(listOf("_pegg/command"), harness.calls.map { it.first })
            val snapshot = harness.controller.snapshotState()
            assertTrue(snapshot.running)
            assertTrue(snapshot.queue.isEmpty())
            assertTrue(snapshot.items.none { it is ChatItem.User })
            val notice = snapshot.items.last() as ChatItem.Notice
            assertEquals("info", notice.level)
            assertEquals("Session renamed to While running", notice.text)
        }
    }

    @Test
    fun `sendPrompt warns when command availability does not match`() = runBlocking {
        val harness = harness(
            listOf(renameCommand(meta(allowIdle = false, allowRunning = true))),
            running = false,
        ) { _, _, _ ->
            throw IllegalStateException("request should not be sent")
        }
        harness.use {
            harness.controller.sendPrompt(
                "/rename Too early",
                context = "",
                includeActiveContext = false,
            )
            assertTrue(harness.calls.isEmpty())
            val snapshot = harness.controller.snapshotState()
            assertTrue(snapshot.items.none { it is ChatItem.User })
            val notice = snapshot.items.last() as ChatItem.Notice
            assertEquals("warn", notice.level)
            assertEquals("/rename can only run while Pegg is working.", notice.text)
        }
    }

    private fun ChatController.setField(name: String, value: Any?) {
        val field = ChatController::class.java.getDeclaredField(name)
        field.isAccessible = true
        field.set(this, value)
    }

    private fun dummyProject(): Project =
        Proxy.newProxyInstance(
            Project::class.java.classLoader,
            arrayOf(Project::class.java),
        ) { proxy, method, args ->
            when (method.name) {
                "toString" -> "CommandTestProject"
                "hashCode" -> System.identityHashCode(proxy)
                "equals" -> proxy === args?.firstOrNull()
                else -> when (method.returnType) {
                    java.lang.Boolean.TYPE -> false
                    java.lang.Integer.TYPE -> 0
                    java.lang.Long.TYPE -> 0L
                    else -> null
                }
            }
        } as Project
}
