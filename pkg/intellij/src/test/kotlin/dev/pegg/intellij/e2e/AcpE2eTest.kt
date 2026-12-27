package dev.pegg.intellij.e2e

import dev.pegg.intellij.acp.ACP_JSON
import dev.pegg.intellij.acp.AcpClient
import dev.pegg.intellij.acp.ModelListResult
import dev.pegg.intellij.acp.SessionForkResult
import dev.pegg.intellij.acp.SessionListResult
import dev.pegg.intellij.acp.SessionNewResult
import dev.pegg.intellij.acp.SessionRevertResult
import dev.pegg.intellij.acp.SessionStateResult
import dev.pegg.intellij.acp.SessionUpdate
import dev.pegg.intellij.acp.textOf
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Tag
import java.io.File
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.ConcurrentHashMap
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@Tag("e2e")
class AcpE2eTest {

    private class AcpHarness(
        val workspace: E2eWorkspace,
        private val onServerRequest: suspend (String, JsonElement?) -> JsonElement,
    ) : AutoCloseable {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val notifications = CopyOnWriteArrayList<Pair<String?, SessionUpdate>>()
        val notificationMethods = CopyOnWriteArrayList<String>()
        val serverRequests = CopyOnWriteArrayList<String>()
        val client = AcpClient(
            cwd = workspace.root,
            binary = workspace.binary.absolutePath,
            environment = workspace.environment,
            version = "e2e",
            scope = scope,
            onNotification = { method, params ->
                notificationMethods.add(method)
                if (method == "session/update" || method == "_pegg/update") {
                    val decoded = runCatching { decodeUpdate(params) }.getOrNull()
                    if (decoded != null) notifications.add(decoded)
                }
            },
            onServerRequest = { method, params ->
                serverRequests.add(method)
                onServerRequest(method, params)
            },
            onExit = {},
        )

        fun resetNotifications() {
            notifications.clear()
            serverRequests.clear()
        }

        fun assistantText(): String = notifications
            .map { it.second }
            .filter { it.sessionUpdate == "agent_message_chunk" }
            .joinToString("") { textOf(it.content) }

        override fun close() {
            client.close()
            scope.cancel()
            workspace.close()
        }
    }

    private fun promptParams(sessionId: String, text: String): JsonElement = buildJsonObject {
        put("sessionId", sessionId)
        put(
            "prompt",
            buildJsonArray {
                add(
                    buildJsonObject {
                        put("type", "text")
                        put("text", text)
                    },
                )
            },
        )
    }

    private suspend fun setModel(client: AcpClient, sessionId: String, model: String) {
        client.request(
            "_pegg/session/set_model",
            buildJsonObject {
                put("sessionId", sessionId)
                put("provider", "e2e")
                put("model", model)
            },
            30_000,
        )
    }

    @Test
    fun `initializes lists models edits files and manages sessions`() = runBlocking {
        val ws = E2eWorkspace()
        val harness = AcpHarness(ws) { method, _ ->
            throw IllegalStateException("Unexpected server request: $method")
        }
        try {
            harness.client.start()
            val init = harness.client.initialize()
            assertTrue(init.protocolVersion >= 1)
            val peggCaps = init.agentCapabilities?.pegg
            assertNotNull(peggCaps)
            assertTrue(peggCaps.permissions == true)
            assertTrue(peggCaps.models == true)
            assertTrue(peggCaps.ask == true)
            assertTrue(peggCaps.history == true)

            val modelList = ACP_JSON.decodeFromJsonElement(
                ModelListResult.serializer(),
                harness.client.request("_pegg/models", buildJsonObject {}, 60_000),
            )
            val ids = modelList.models.map { it.model.id }.toSet()
            assertTrue(ids.containsAll(E2eConstants.scenarioModels), "missing scenario models: $ids")
            assertTrue(modelList.models.all { it.provider == "e2e" })
            for (decision in E2eConstants.decisionModels) {
                assertFalse(ids.contains(decision), "decision model $decision leaked into LLM models")
            }

            val created = ACP_JSON.decodeFromJsonElement(
                SessionNewResult.serializer(),
                harness.client.request(
                    "session/new",
                    buildJsonObject { put("cwd", ws.root.absolutePath) },
                    60_000,
                ),
            )
            assertTrue(created.sessionId.isNotBlank())
            val peggSessionId = created.peggSessionId ?: error("session/new did not return a pegg session id")
            assertTrue(peggSessionId.isNotBlank())
            assertEquals("allow", created.permissionMode)
            val sessionId = created.sessionId

            setModel(harness.client, sessionId, E2eConstants.MODEL_EDIT)
            harness.resetNotifications()
            val editResult = parsePromptResult(
                harness.client.request(
                    "session/prompt",
                    promptParams(sessionId, "please edit the file"),
                    60_000,
                ),
            )
            assertEquals("end_turn", editResult.stopReason)
            assertEquals(E2eConstants.EDITED_CONTENT, ws.readFile(E2eConstants.EDITED_FILE))

            val toolCalls = harness.notifications.map { it.second }
                .filter { it.sessionUpdate == "tool_call" }
            assertTrue(
                toolCalls.any { it.toolCallId == "call_e2e_write" && it.name == "write" },
                "expected write tool call, got $toolCalls",
            )
            val toolUpdates = harness.notifications.map { it.second }
                .filter { it.sessionUpdate == "tool_call_update" && it.toolCallId == "call_e2e_write" }
            assertTrue(toolUpdates.any { it.status == "completed" }, "expected completed tool update: $toolUpdates")
            assertTrue(
                harness.assistantText().contains("E2E edit complete:"),
                "assistant text was: ${harness.assistantText()}",
            )

            setModel(harness.client, sessionId, E2eConstants.MODEL_ECHO)
            harness.resetNotifications()
            val echoResult = parsePromptResult(
                harness.client.request(
                    "session/prompt",
                    promptParams(sessionId, "fork point"),
                    60_000,
                ),
            )
            assertEquals("end_turn", echoResult.stopReason)
            assertTrue(harness.assistantText().contains("E2E echo: fork point"))
            assertTrue(harness.notifications.any { it.second.sessionUpdate == "agent_thought_chunk" })

            harness.client.request(
                "_pegg/session/rename",
                buildJsonObject {
                    put("sessionId", sessionId)
                    put("title", "IntelliJ E2E session")
                },
                30_000,
            )
            val history = harness.client.request(
                "_pegg/session/history",
                buildJsonObject {
                    put("sessionId", peggSessionId)
                    put("cwd", ws.root.absolutePath)
                    put("limit", 100)
                },
                30_000,
            ) as JsonObject
            assertTrue((jsonIntOrNull(history, "oldestSeq") ?: 0) > 0)

            harness.client.request(
                "session/set_mode",
                buildJsonObject {
                    put("sessionId", sessionId)
                    put("modeId", "plan")
                },
                30_000,
            )
            waitUntil(description = "mode update notification") {
                harness.notifications.any {
                    it.second.sessionUpdate == "current_mode_update" && it.second.currentModeId == "plan"
                }
            }

            val list = ACP_JSON.decodeFromJsonElement(
                SessionListResult.serializer(),
                harness.client.request(
                    "session/list",
                    buildJsonObject {
                        put("cwd", ws.root.absolutePath)
                        put("all", true)
                        put("limit", 100)
                    },
                    60_000,
                ),
            )
            val listed = list.sessions.firstOrNull { it.id == peggSessionId }
            assertNotNull(listed, "session $peggSessionId missing from ${list.sessions}")
            assertEquals("IntelliJ E2E session", listed.title)
            assertTrue(!listed.provider.isNullOrBlank(), "session provider missing: $listed")
            assertEquals(E2eConstants.MODEL_ECHO, listed.model)
            assertEquals("plan", listed.mode)

            val fork = ACP_JSON.decodeFromJsonElement(
                SessionForkResult.serializer(),
                harness.client.request(
                    "_pegg/session/fork",
                    buildJsonObject {
                        put("sessionId", sessionId)
                        put("userMessageIndex", 1)
                    },
                    60_000,
                ),
            )
            assertTrue(fork.sessionId.isNotBlank())
            assertNotEquals(peggSessionId, fork.sessionId)
            assertEquals(peggSessionId, fork.parentId)

            val forkList = ACP_JSON.decodeFromJsonElement(
                SessionListResult.serializer(),
                harness.client.request(
                    "session/list",
                    buildJsonObject {
                        put("cwd", ws.root.absolutePath)
                        put("all", true)
                        put("limit", 100)
                    },
                    60_000,
                ),
            )
            assertTrue(forkList.sessions.any { it.id == fork.sessionId }, "fork missing from list: ${forkList.sessions}")
            assertTrue(forkList.sessions.any { it.id == peggSessionId })

            val loaded = ACP_JSON.decodeFromJsonElement(
                SessionStateResult.serializer(),
                harness.client.request(
                    "session/load",
                    buildJsonObject {
                        put("sessionId", fork.sessionId)
                        put("cwd", ws.root.absolutePath)
                        put("historyLimit", 100)
                    },
                    60_000,
                ),
            )
            assertEquals("plan", loaded.mode)

            val revert = ACP_JSON.decodeFromJsonElement(
                SessionRevertResult.serializer(),
                harness.client.request(
                    "_pegg/session/revert",
                    buildJsonObject {
                        put("sessionId", sessionId)
                        put("userMessageIndex", 1)
                    },
                    60_000,
                ),
            )
            assertTrue(revert.removed >= 1)
            assertTrue(revert.snapshotId?.isNotBlank() == true)

            harness.client.request(
                "session/delete",
                buildJsonObject { put("sessionId", fork.sessionId) },
                30_000,
            )
            harness.client.request(
                "session/delete",
                buildJsonObject { put("sessionId", peggSessionId) },
                30_000,
            )
            val afterDelete = ACP_JSON.decodeFromJsonElement(
                SessionListResult.serializer(),
                harness.client.request(
                    "session/list",
                    buildJsonObject {
                        put("cwd", ws.root.absolutePath)
                        put("all", true)
                        put("limit", 100)
                    },
                    60_000,
                ),
            )
            assertTrue(afterDelete.sessions.none { it.id == fork.sessionId || it.id == peggSessionId })
        } finally {
            harness.close()
        }
    }

    @Test
    fun `handles permission approval and rejection`() = runBlocking {
        val ws = E2eWorkspace(permissionDefault = "allow", permissionRules = mapOf("bash" to "ask"))
        val decisions = ConcurrentHashMap<String, String>()
        val harness = AcpHarness(ws) { method, params ->
            when (method) {
                "session/request_permission" -> {
                    val decoded = parsePermissionParams(params)
                    val sessionId = decoded.sessionId ?: error("permission request missing sessionId")
                    val outcome = decisions[sessionId] ?: "reject_once"
                    permissionOutcome(outcome)
                }
                "_pegg/ask" -> {
                    val decoded = parseAskParams(params)
                    if (decoded.questions.any { it.id == "reason" }) {
                        answersResult(mapOf("reason" to "rejected by e2e"))
                    } else {
                        answersResult(emptyMap())
                    }
                }
                "elicitation/create" -> {
                    val obj = params as? JsonObject ?: error("elicitation params missing: $params")
                    val properties = obj["requestedSchema"]?.jsonObject?.get("properties")?.jsonObject
                    if (properties?.containsKey("reason") == true) {
                        buildJsonObject {
                            put("action", "accept")
                            put(
                                "content",
                                buildJsonObject { put("reason", "rejected by e2e") },
                            )
                        }
                    } else {
                        buildJsonObject { put("action", "decline") }
                    }
                }
                else -> throw IllegalStateException("Unsupported server request: $method")
            }
        }
        try {
            harness.client.start()
            harness.client.initialize()
            harness.resetNotifications()

            val allowSession = ACP_JSON.decodeFromJsonElement(
                SessionNewResult.serializer(),
                harness.client.request(
                    "session/new",
                    buildJsonObject { put("cwd", ws.root.absolutePath) },
                    60_000,
                ),
            )
            decisions[allowSession.sessionId] = "allow_once"
            setModel(harness.client, allowSession.sessionId, E2eConstants.MODEL_PERMISSION)
            val allowResult = parsePromptResult(
                harness.client.request(
                    "session/prompt",
                    promptParams(allowSession.sessionId, "run permission probe"),
                    60_000,
                ),
            )
            assertEquals("end_turn", allowResult.stopReason)
            assertEquals(E2eConstants.PERMISSION_OUTPUT, ws.readFile(E2eConstants.PERMISSION_PROBE_FILE))
            assertTrue(harness.serverRequests.contains("session/request_permission"))
            assertTrue(
                harness.notifications.map { it.second }.any {
                    it.sessionUpdate == "tool_call_update" &&
                        it.toolCallId == "call_e2e_permission" &&
                        it.status == "completed"
                },
                "expected completed permission tool update: ${harness.notifications}",
            )

            val probe = ws.file(E2eConstants.PERMISSION_PROBE_FILE)
            assertTrue(probe.delete(), "could not remove permission probe before reject flow")

            val rejectSession = ACP_JSON.decodeFromJsonElement(
                SessionNewResult.serializer(),
                harness.client.request(
                    "session/new",
                    buildJsonObject { put("cwd", ws.root.absolutePath) },
                    60_000,
                ),
            )
            decisions[rejectSession.sessionId] = "reject_once"
            setModel(harness.client, rejectSession.sessionId, E2eConstants.MODEL_PERMISSION)
            harness.resetNotifications()
            val rejectResult = parsePromptResult(
                harness.client.request(
                    "session/prompt",
                    promptParams(rejectSession.sessionId, "run permission probe rejected"),
                    60_000,
                ),
            )
            assertEquals("end_turn", rejectResult.stopReason)
            assertFalse(probe.exists(), "rejected permission must not create ${probe.name}")
            assertTrue(harness.serverRequests.contains("session/request_permission"))
            assertTrue(
                harness.notifications.map { it.second }.any {
                    it.sessionUpdate == "tool_call_update" &&
                        it.toolCallId == "call_e2e_permission" &&
                        it.status == "failed"
                },
                "expected failed permission tool update: ${harness.notifications}",
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun `asks the client for an answer`() = runBlocking {
        val ws = E2eWorkspace()
        val seenQuestions = CopyOnWriteArrayList<String>()
        val harness = AcpHarness(ws) { method, params ->
            when (method) {
                "_pegg/ask" -> {
                    val decoded = parseAskParams(params)
                    val question = decoded.questions.firstOrNull { it.id == E2eConstants.ASK_QUESTION_ID }
                    assertNotNull(question, "missing e2e question: ${decoded.questions}")
                    assertEquals(E2eConstants.ASK_QUESTION_TEXT, question.question)
                    seenQuestions.add(question.id)
                    answersResult(mapOf(E2eConstants.ASK_QUESTION_ID to "forty-two"))
                }
                "elicitation/create" -> {
                    val obj = params as? JsonObject ?: error("elicitation params missing: $params")
                    assertEquals("form", obj["mode"]?.jsonPrimitive?.contentOrNull)
                    val schema = obj["requestedSchema"]?.jsonObject ?: error("elicitation schema missing: $obj")
                    val properties = schema["properties"]?.jsonObject ?: error("elicitation properties missing: $schema")
                    assertTrue(properties.containsKey(E2eConstants.ASK_QUESTION_ID), "missing e2e question: $properties")
                    seenQuestions.add(E2eConstants.ASK_QUESTION_ID)
                    buildJsonObject {
                        put("action", "accept")
                        put(
                            "content",
                            buildJsonObject {
                                put(E2eConstants.ASK_QUESTION_ID, "forty-two")
                            },
                        )
                    }
                }
                else -> throw IllegalStateException("Unsupported server request: $method")
            }
        }
        try {
            harness.client.start()
            harness.client.initialize()
            harness.resetNotifications()
            val session = ACP_JSON.decodeFromJsonElement(
                SessionNewResult.serializer(),
                harness.client.request(
                    "session/new",
                    buildJsonObject { put("cwd", ws.root.absolutePath) },
                    60_000,
                ),
            )
            setModel(harness.client, session.sessionId, E2eConstants.MODEL_ASK)
            val result = parsePromptResult(
                harness.client.request(
                    "session/prompt",
                    promptParams(session.sessionId, "ask me"),
                    60_000,
                ),
            )
            assertEquals("end_turn", result.stopReason)
            assertTrue(seenQuestions.contains(E2eConstants.ASK_QUESTION_ID))
            assertTrue(
                harness.serverRequests.any { it == "_pegg/ask" || it == "elicitation/create" },
                "expected ask request, got ${harness.serverRequests}",
            )
            assertTrue(
                harness.assistantText().contains("forty-two"),
                "assistant text was: ${harness.assistantText()}",
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun `cancels a slow prompt and reverts the session`() = runBlocking {
        val ws = E2eWorkspace()
        val harness = AcpHarness(ws) { method, _ ->
            throw IllegalStateException("Unsupported server request: $method")
        }
        try {
            harness.client.start()
            harness.client.initialize()
            harness.resetNotifications()
            val session = ACP_JSON.decodeFromJsonElement(
                SessionNewResult.serializer(),
                harness.client.request(
                    "session/new",
                    buildJsonObject { put("cwd", ws.root.absolutePath) },
                    60_000,
                ),
            )
            setModel(harness.client, session.sessionId, E2eConstants.MODEL_SLOW)

            val promptJob = async(Dispatchers.IO) {
                harness.client.request(
                    "session/prompt",
                    promptParams(session.sessionId, "cancel me"),
                    60_000,
                )
            }
            waitUntil(description = "slow prompt initial chunk") {
                harness.notifications.any {
                    it.second.sessionUpdate == "agent_message_chunk" &&
                        textOf(it.second.content).contains(E2eConstants.SLOW_INITIAL)
                }
            }
            val cancelledAt = System.nanoTime()
            harness.client.cancelPrompt(session.sessionId)
            val response = withTimeout(5_000) { promptJob.await() }
            val elapsedMs = (System.nanoTime() - cancelledAt) / 1_000_000
            assertTrue(elapsedMs < 3_500, "cancel took ${elapsedMs}ms; slow delay was not interrupted")

            val result = parsePromptResult(response)
            assertEquals("cancelled", result.stopReason)
            val autoRevert = result.autoRevert
            assertNotNull(autoRevert, "expected autoRevert metadata: $response")
            assertEquals("cancel me", autoRevert.text)
            assertTrue(autoRevert.removed >= 1)
            assertNotNull(autoRevert.snapshotId)
            assertTrue(autoRevert.snapshotId!!.isNotBlank())

            val list = ACP_JSON.decodeFromJsonElement(
                SessionListResult.serializer(),
                harness.client.request(
                    "session/list",
                    buildJsonObject {
                        put("cwd", ws.root.absolutePath)
                        put("all", true)
                        put("limit", 100)
                    },
                    60_000,
                ),
            )
            assertTrue(
                list.sessions.none { it.id == session.peggSessionId },
                "auto-reverted session should have no messages: ${list.sessions}",
            )
        } finally {
            harness.close()
        }
    }
}
