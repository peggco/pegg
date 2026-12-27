package dev.pegg.intellij.e2e

import com.intellij.openapi.project.Project
import dev.pegg.intellij.acp.ChatItem
import dev.pegg.intellij.acp.ChatState
import dev.pegg.intellij.acp.PendingInteraction
import dev.pegg.intellij.binary.BinaryManager
import dev.pegg.intellij.chat.ChatController
import dev.pegg.intellij.chat.ChatControllerSeams
import dev.pegg.intellij.settings.PeggSettings
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.jupiter.api.Tag
import java.lang.reflect.Proxy
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@Tag("e2e")
class ChatControllerE2eTest {

    private class ControllerHarness(val ws: E2eWorkspace) : AutoCloseable {
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val project: Project = dummyProject()
        val settingsState = PeggSettings.State(
            provider = "",
            model = "",
            defaultMode = "auto",
            includeActiveFile = false,
            includeSelection = false,
            notifyOnComplete = false,
            env = ws.environment.toMutableMap(),
        )
        @Volatile var savedAcpSessionId: String? = null
        @Volatile var savedPeggSessionId: String? = null

        val controller = ChatController(
            project,
            BinaryManager(project),
            scope,
            ChatControllerSeams(
                root = { ws.root.absolutePath },
                trusted = { true },
                settings = { settingsState },
                storedSessionId = { savedPeggSessionId },
                saveStoredSession = { acp, pegg ->
                    savedAcpSessionId = acp
                    savedPeggSessionId = pegg
                },
                ensureBinary = { ws.binary.absolutePath },
                prepareBinary = { block -> block() },
                invalidateBinary = {},
                activeContext = { "" },
                applicationActive = { true },
                notifyCompletion = {},
            ),
        ).also { it.setChatVisible { true } }

        fun snapshot(): ChatState = controller.snapshotState()

        suspend fun waitForState(
            description: String,
            timeoutMs: Long = 20_000,
            predicate: (ChatState) -> Boolean,
        ) {
            waitUntil(timeoutMs, description) { predicate(snapshot()) }
        }

        override fun close() {
            controller.dispose()
            scope.cancel()
            ws.close()
        }
    }

    private fun ChatState.userItems(): List<ChatItem.User> = items.filterIsInstance<ChatItem.User>()
    private fun ChatState.assistantText(): String = items.filterIsInstance<ChatItem.Assistant>().joinToString("") { it.text }
    private fun ChatState.toolItems() = items.filterIsInstance<ChatItem.Tool>()

    @Test
    fun `streams edits updates controller state and manages sessions`() = runBlocking {
        val harness = ControllerHarness(E2eWorkspace())
        try {
            val states = CopyOnWriteArrayList<ChatState>()
            harness.controller.addStateListener { states.add(it) }
            harness.controller.activate()
            val activated = harness.snapshot()
            assertTrue(activated.connected)
            assertNotNull(activated.acpSessionId)
            assertNotNull(activated.peggSessionId)
            assertEquals(activated.peggSessionId, harness.savedPeggSessionId)
            assertTrue(activated.historySupported)

            val models = harness.controller.models()
            val modelIds = models.map { it.model.id }.toSet()
            assertTrue(modelIds.containsAll(E2eConstants.scenarioModels), "missing models: $modelIds")
            assertTrue(E2eConstants.decisionModels.none { it in modelIds }, "decision models leaked: $modelIds")

            harness.controller.setModel("e2e", E2eConstants.MODEL_EDIT)
            val selected = harness.snapshot()
            assertEquals("e2e", selected.provider)
            assertEquals(E2eConstants.MODEL_EDIT, selected.model)

            harness.controller.sendPrompt("make an edit", context = "", includeActiveContext = false)
            assertEquals(E2eConstants.EDITED_CONTENT, harness.ws.readFile(E2eConstants.EDITED_FILE))
            val edited = harness.snapshot()
            assertFalse(edited.running)
            assertEquals(1, edited.userItems().size)
            assertEquals("make an edit", edited.userItems().first().text)
            val writeTool = edited.toolItems().firstOrNull { it.tool.name == "write" }
            assertNotNull(writeTool, "expected write tool item in ${edited.items}")
            assertEquals("completed", writeTool.tool.status)
            assertEquals(E2eConstants.EDITED_FILE, writeTool.tool.diff?.path)
            assertTrue(edited.assistantText().contains("E2E edit complete:"), edited.assistantText())
            assertTrue(states.any { it.running }, "state listener never saw running=true")
            assertTrue(states.any { it.items.isNotEmpty() }, "state listener never saw items")

            val originalPeggId = harness.snapshot().peggSessionId!!
            harness.controller.renameSession(originalPeggId, "Controller E2E")
            assertEquals("Controller E2E", harness.snapshot().title)
            val listed = harness.controller.listSessions().firstOrNull { it.id == originalPeggId }
            assertNotNull(listed, "renamed session not listed")
            assertEquals("Controller E2E", listed.title)
            assertEquals(E2eConstants.MODEL_EDIT, listed.model)

            harness.controller.setMode("plan")
            assertEquals("plan", harness.snapshot().mode)

            harness.controller.setModel("e2e", E2eConstants.MODEL_ECHO)
            harness.controller.sendPrompt("fork point", context = "", includeActiveContext = false)
            val withTwoTurns = harness.snapshot()
            assertTrue(withTwoTurns.assistantText().contains("E2E echo: fork point"))
            val secondUser = withTwoTurns.userItems().last()

            val composerTexts = CopyOnWriteArrayList<String>()
            harness.controller.addComposerTextListener { composerTexts.add(it) }
            harness.controller.forkMessage(secondUser.id)
            waitUntil(description = "forked session load") {
                val current = harness.snapshot()
                current.peggSessionId != originalPeggId &&
                    current.items.any { it is ChatItem.User && it.text == "make an edit" }
            }
            val forked = harness.snapshot()
            assertNotNull(forked.peggSessionId)
            assertNotEquals(originalPeggId, forked.peggSessionId)
            assertTrue(forked.items.none { it is ChatItem.User && it.text == "fork point" })
            assertTrue(forked.assistantText().contains("E2E edit complete:"))
            assertTrue(composerTexts.contains("fork point"))
            val forkedPeggId = forked.peggSessionId!!
            val forkedFirstUser = forked.userItems().firstOrNull()
            assertNotNull(forkedFirstUser, "forked history missing user message: ${forked.items}")

            harness.controller.revertMessage(forkedFirstUser.id)
            val reverted = harness.snapshot()
            assertTrue(reverted.items.none { it is ChatItem.User && it.text == "make an edit" })
            assertTrue(composerTexts.contains("make an edit"))
            harness.controller.deleteSession(forkedPeggId)
            val afterDelete = harness.snapshot()
            assertNotEquals(forkedPeggId, afterDelete.peggSessionId)
            assertNotNull(afterDelete.acpSessionId)
            assertTrue(harness.controller.listSessions().none { it.id == forkedPeggId })
        } finally {
            harness.close()
        }
    }

    @Test
    fun `routes permission requests through pending state and responds`() = runBlocking {
        val harness = ControllerHarness(
            E2eWorkspace(permissionDefault = "allow", permissionRules = mapOf("bash" to "ask")),
        )
        try {
            harness.controller.activate()
            harness.controller.setModel("e2e", E2eConstants.MODEL_PERMISSION)
            val allowJob = launch(Dispatchers.IO) {
                harness.controller.sendPrompt("run permission probe", context = "", includeActiveContext = false)
            }
            harness.waitForState("permission pending state") { state ->
                state.pending.any { it is PendingInteraction.Permission }
            }
            val pendingAllow = harness.snapshot().pending.filterIsInstance<PendingInteraction.Permission>().single()
            assertTrue(pendingAllow.options.any { it.optionId == "allow_once" })
            assertTrue(pendingAllow.options.any { it.optionId == "reject_once" })
            assertTrue(harness.snapshot().running)
            harness.controller.respondPermission(pendingAllow.id, "allow_once")
            withTimeout(20_000) { allowJob.join() }
            assertEquals(
                E2eConstants.PERMISSION_OUTPUT,
                harness.ws.readFile(E2eConstants.PERMISSION_PROBE_FILE),
            )
            val allowed = harness.snapshot()
            assertFalse(allowed.running)
            assertTrue(allowed.pending.isEmpty())
            val bashTool = allowed.toolItems().firstOrNull { it.tool.name == "bash" }
            assertNotNull(bashTool, "expected bash tool in ${allowed.items}")
            assertEquals("completed", bashTool.tool.status)

            harness.controller.newSession()
            harness.controller.setModel("e2e", E2eConstants.MODEL_PERMISSION)
            val probe = harness.ws.file(E2eConstants.PERMISSION_PROBE_FILE)
            assertTrue(probe.delete())
            val rejectJob = launch(Dispatchers.IO) {
                harness.controller.sendPrompt("run rejected permission probe", context = "", includeActiveContext = false)
            }
            harness.waitForState("rejected permission pending state") { state ->
                state.pending.any { it is PendingInteraction.Permission }
            }
            val pendingReject = harness.snapshot().pending.filterIsInstance<PendingInteraction.Permission>().single()
            harness.controller.respondPermission(pendingReject.id, "reject_once")
            harness.waitForState("reject reason question") { state ->
                state.pending.any { it is PendingInteraction.Question }
            }
            val reasonPending = harness.snapshot().pending.filterIsInstance<PendingInteraction.Question>().single()
            assertTrue(
                reasonPending.questions.any { it.id == "reason" },
                "expected reject reason question: ${reasonPending.questions}",
            )
            harness.controller.respondQuestion(reasonPending.id, mapOf("reason" to "rejected by e2e"))
            withTimeout(20_000) { rejectJob.join() }
            assertFalse(probe.exists(), "rejected permission must not create ${probe.name}")
            val rejected = harness.snapshot()
            assertFalse(rejected.running)
            assertTrue(rejected.pending.isEmpty())
            val rejectedTool = rejected.toolItems().firstOrNull { it.tool.name == "bash" }
            assertNotNull(rejectedTool, "expected rejected bash tool in ${rejected.items}")
            assertEquals("failed", rejectedTool.tool.status)
            assertTrue(
                rejectedTool.tool.error?.contains("rejected by e2e") == true ||
                    rejectedTool.tool.error?.contains("permission denied") == true,
                "unexpected rejection error: ${rejectedTool.tool.error}",
            )
        } finally {
            harness.close()
        }
    }

    @Test
    fun `routes ask requests through pending state and responds`() = runBlocking {
        val harness = ControllerHarness(E2eWorkspace())
        try {
            harness.controller.activate()
            harness.controller.setModel("e2e", E2eConstants.MODEL_ASK)
            val job = launch(Dispatchers.IO) {
                harness.controller.sendPrompt("ask the user", context = "", includeActiveContext = false)
            }
            harness.waitForState("question pending state") { state ->
                state.pending.any { it is PendingInteraction.Question }
            }
            val pending = harness.snapshot().pending.filterIsInstance<PendingInteraction.Question>().single()
            val question = pending.questions.firstOrNull { it.id == E2eConstants.ASK_QUESTION_ID }
            assertNotNull(question, "missing ask question: ${pending.questions}")
            assertEquals(E2eConstants.ASK_QUESTION_TEXT, question.question)
            assertTrue(harness.snapshot().running)
            harness.controller.respondQuestion(
                pending.id,
                mapOf(E2eConstants.ASK_QUESTION_ID to "controller-answer-42"),
            )
            withTimeout(20_000) { job.join() }
            val answered = harness.snapshot()
            assertFalse(answered.running)
            assertTrue(answered.pending.isEmpty())
            assertTrue(answered.assistantText().contains("controller-answer-42"), answered.assistantText())
            val askTool = answered.toolItems().firstOrNull { it.tool.name == "askuserquestion" }
            assertNotNull(askTool, "expected askuserquestion tool in ${answered.items}")
            assertEquals("completed", askTool.tool.status)
        } finally {
            harness.close()
        }
    }

    @Test
    fun `cancels slow prompt and auto reverts controller state`() = runBlocking {
        val harness = ControllerHarness(E2eWorkspace())
        try {
            harness.controller.activate()
            harness.controller.setModel("e2e", E2eConstants.MODEL_SLOW)
            val peggSessionId = harness.snapshot().peggSessionId!!
            val composerTexts = CopyOnWriteArrayList<String>()
            harness.controller.addComposerTextListener { composerTexts.add(it) }
            val job = launch(Dispatchers.IO) {
                harness.controller.sendPrompt("cancel this prompt", context = "", includeActiveContext = false)
            }
            harness.waitForState("slow initial stream") { state ->
                state.running && state.assistantText().contains(E2eConstants.SLOW_INITIAL)
            }
            val cancelledAt = System.nanoTime()
            harness.controller.cancel()
            withTimeout(20_000) { job.join() }
            val elapsedMs = (System.nanoTime() - cancelledAt) / 1_000_000
            assertTrue(elapsedMs < 3_500, "controller cancel took ${elapsedMs}ms")
            val cancelled = harness.snapshot()
            assertFalse(cancelled.running)
            assertTrue(cancelled.items.none { it is ChatItem.User && it.text == "cancel this prompt" })
            assertTrue(cancelled.items.none { it is ChatItem.Assistant && it.text.contains(E2eConstants.SLOW_INITIAL) })
            assertTrue(composerTexts.contains("cancel this prompt"), "auto-revert did not restore composer text")
            assertTrue(
                harness.controller.listSessions().none { it.id == peggSessionId },
                "auto-reverted session should remain hidden from history",
            )
        } finally {
            harness.close()
        }
    }
}

private fun dummyProject(): Project {
    return Proxy.newProxyInstance(
        Project::class.java.classLoader,
        arrayOf(Project::class.java),
    ) { proxy, method, args ->
        when (method.name) {
            "toString" -> "E2eDummyProject"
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
