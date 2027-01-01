package dev.pegg.intellij.e2e

import dev.pegg.intellij.acp.ACP_JSON
import dev.pegg.intellij.acp.InitializeResult
import dev.pegg.intellij.acp.PermissionParams
import dev.pegg.intellij.acp.SessionUpdate
import dev.pegg.intellij.acp.AskParams
import dev.pegg.intellij.acp.PromptResult
import kotlinx.coroutines.delay
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import java.io.File
import java.nio.file.Files

internal object E2eConstants {
    const val MODEL_ECHO = "e2e-echo"
    const val MODEL_TOOLS = "e2e-tools"
    const val MODEL_EDIT = "e2e-edit"
    const val MODEL_SHELL = "e2e-shell"
    const val MODEL_PERMISSION = "e2e-permission"
    const val MODEL_ASK = "e2e-ask"
    const val MODEL_SUBAGENT = "e2e-subagent"
    const val MODEL_FULL_TOOLS = "e2e-full-tools"
    const val MODEL_MCP = "e2e-mcp"
    const val MODEL_LSP = "e2e-lsp"
    const val MODEL_WEB = "e2e-web"
    const val MODEL_SLOW = "e2e-slow"
    const val MODEL_ERROR = "e2e-error"
    const val MODEL_DECISION_ALLOW = "e2e-decision-allow"
    const val MODEL_DECISION_DENY = "e2e-decision-deny"

    const val PROBE_FILE = "probe.txt"
    const val PROBE_CONTENT = "probe content\n"
    const val EDITED_FILE = "e2e_edit.txt"
    const val EDITED_CONTENT = "edited by e2e"
    const val PERMISSION_PROBE_FILE = "permission_probe.txt"
    const val PERMISSION_OUTPUT = "permission-ok"
    const val ASK_QUESTION_ID = "e2e-answer"
    const val ASK_QUESTION_TEXT = "What is the E2E answer?"
    const val SLOW_INITIAL = "E2E slow start"
    const val SLOW_FINAL = "E2E slow done"

    val scenarioModels = listOf(
        MODEL_ECHO,
        MODEL_TOOLS,
        MODEL_EDIT,
        MODEL_SHELL,
        MODEL_PERMISSION,
        MODEL_ASK,
        MODEL_SUBAGENT,
        MODEL_FULL_TOOLS,
        MODEL_MCP,
        MODEL_LSP,
        MODEL_WEB,
        MODEL_SLOW,
        MODEL_ERROR,
    )

    val decisionModels = listOf(MODEL_DECISION_ALLOW, MODEL_DECISION_DENY)
}

internal fun peggBinary(): File {
    val configured = System.getenv("PEGG_TEST_BINARY")?.trim().orEmpty()
    val candidates = buildList {
        if (configured.isNotEmpty()) add(File(configured))
        add(File("../../bin/pegg").absoluteFile)
    }
    return candidates.firstOrNull { it.isFile } ?: throw IllegalStateException(
        "PEGG_TEST_BINARY is not set and ../../bin/pegg was not found; " +
            "build ./bin/pegg or run scripts/e2e/run.sh before IntelliJ e2eTest.",
    )
}

internal fun mockLlmUrl(): String {
    val url = System.getenv("PEGG_E2E_LLM_URL")?.trim().orEmpty()
    check(url.isNotEmpty()) {
        "PEGG_E2E_LLM_URL must be set to the fixture mock LLM base URL for IntelliJ e2eTest."
    }
    return url.trimEnd('/')
}

internal class E2eWorkspace(
    permissionDefault: String = "allow",
    permissionRules: Map<String, String> = emptyMap(),
) : AutoCloseable {
    val url: String = mockLlmUrl()
    val binary: File = peggBinary()
    val home: File = Files.createTempDirectory("pegg-intellij-e2e-home-").toFile()
    val root: File = Files.createTempDirectory("pegg-intellij-e2e-workspace-").toFile()

    val environment: Map<String, String> = linkedMapOf(
        "HOME" to home.absolutePath,
        "USERPROFILE" to home.absolutePath,
        "XDG_CONFIG_HOME" to File(home, ".config").path,
        "XDG_CACHE_HOME" to File(home, ".cache").path,
        "XDG_DATA_HOME" to File(home, ".local/share").path,
        "PEGG_SCHEDULER" to "0",
        "PEGG_LOG_LEVEL" to "error",
        "PEGG_MODELS_DATA_URL" to "$url/models-v2.json",
    )

    init {
        writeConfig(permissionDefault, permissionRules)
        writeFile(E2eConstants.PROBE_FILE, E2eConstants.PROBE_CONTENT)
        writeFile("go.mod", "module e2e-workspace\n\ngo 1.22\n")
        writeFile("main.go", "package main\n\nfunc main() {}\n")
        writeFile("AGENTS.md", "# E2E test workspace\n\nE2E agents marker\n")
        writeFile(".pegg/rules/e2e-rule.md", "E2E rule marker\n")
        writeFile(".pegg/skills/e2e-skill/SKILL.md", "---\nname: e2e-skill\ndescription: E2E test skill\nwhen_to_use: Use during E2E tests\n---\n\n# E2E Test Skill\n")
    }

    fun file(relative: String): File = if (File(relative).isAbsolute) File(relative) else File(root, relative)

    fun writeFile(relative: String, content: String) {
        val target = file(relative)
        target.parentFile?.mkdirs()
        target.writeText(content)
    }

    fun readFile(relative: String): String = file(relative).readText()

    private fun writeConfig(permissionDefault: String, permissionRules: Map<String, String>) {
        val chatUrl = "$url/v1"
        val decisionUrl = "$url/decisions"
        val config = buildJsonObject {
            put(
                "providers",
                buildJsonArray {
                    add(
                        buildJsonObject {
                            put("provider", "e2e")
                            put("driver", "openai")
                            put("base_url", chatUrl)
                            put("api_key", "e2e")
                            put(
                                "models",
                                buildJsonArray {
                                    for (id in E2eConstants.scenarioModels + E2eConstants.decisionModels) {
                                        val decision = id.contains("decision", ignoreCase = true)
                                        add(
                                            buildJsonObject {
                                                put("id", id)
                                                put("name", id)
                                                put("object", "model")
                                                put(
                                                    "config",
                                                    buildJsonObject {
                                                        put("base_url", if (decision) decisionUrl else chatUrl)
                                                        if (!decision) {
                                                            put("tool_call", true)
                                                            put("supports_reasoning", true)
                                                        }
                                                    },
                                                )
                                            },
                                        )
                                    }
                                },
                            )
                        },
                    )
                },
            )
            put(
                "logger",
                buildJsonObject {
                    put("driver", "console")
                    put("level", "error")
                    put("max_log_count", 1000)
                },
            )
            put("cache", buildJsonObject { put("driver", "sqlite") })
            put("session", buildJsonObject { put("driver", "sqlite") })
            put(
                "notification",
                buildJsonObject {
                    put("drivers", JsonArray(emptyList()))
                    put("enabled", false)
                },
            )
            put(
                "permission",
                buildJsonObject {
                    put("default", permissionDefault)
                    put(
                        "rules",
                        buildJsonObject {
                            permissionRules.forEach { (tool, mode) -> put(tool, mode) }
                        },
                    )
                },
            )
            put("plugins", buildJsonObject { put("enabled", false) })
            put("connect", buildJsonObject { put("enabled", false) })
            put("scheduler", buildJsonObject { put("enabled", false) })
            put("memory", buildJsonObject { put("enabled", false) })
            put(
                "smart_router",
                buildJsonObject {
                    put("enabled", false)
                    put("agents", buildJsonObject { })
                },
            )
            put("onboarding", buildJsonObject { put("provider_setup_dismissed", true) })
        }
        val dir = File(home, ".pegg")
        dir.mkdirs()
        val json = Json { prettyPrint = true }.encodeToString(JsonElement.serializer(), config)
        File(dir, "pegg.json").writeText(json)
    }

    override fun close() {
        home.deleteRecursively()
        root.deleteRecursively()
    }
}

internal fun permissionOutcome(optionId: String): JsonElement = buildJsonObject {
    put(
        "outcome",
        buildJsonObject {
            put("outcome", "selected")
            put("optionId", optionId)
        },
    )
}

internal fun answersResult(answers: Map<String, String>): JsonElement = buildJsonObject {
    put(
        "answers",
        buildJsonObject {
            answers.forEach { (key, value) -> put(key, value) }
        },
    )
}

internal fun decodeUpdate(params: JsonElement?): Pair<String?, SessionUpdate> {
    val obj = params as? JsonObject ?: error("notification params is not an object: $params")
    val sessionId = (obj["sessionId"] as? JsonPrimitive)?.content
    val updateElement = obj["update"] ?: error("notification has no update: $obj")
    val update = ACP_JSON.decodeFromJsonElement(SessionUpdate.serializer(), updateElement)
    return sessionId to update
}

internal fun parseAskParams(params: JsonElement?): AskParams =
    params?.let { ACP_JSON.decodeFromJsonElement(AskParams.serializer(), it) } ?: AskParams()

internal fun parsePermissionParams(params: JsonElement?): PermissionParams =
    params?.let { ACP_JSON.decodeFromJsonElement(PermissionParams.serializer(), it) } ?: PermissionParams()

internal fun parsePromptResult(element: JsonElement): PromptResult =
    ACP_JSON.decodeFromJsonElement(PromptResult.serializer(), element)

internal fun parseInitializeResult(element: JsonElement): InitializeResult =
    ACP_JSON.decodeFromJsonElement(InitializeResult.serializer(), element)

internal fun jsonIntOrNull(element: JsonElement?, key: String): Int? =
    ((element as? JsonObject)?.get(key) as? JsonPrimitive)?.intOrNull

internal suspend fun waitUntil(
    timeoutMs: Long = 20_000,
    description: String = "condition",
    predicate: () -> Boolean,
) {
    val deadline = System.nanoTime() + timeoutMs * 1_000_000
    while (!predicate()) {
        if (System.nanoTime() > deadline) {
            throw AssertionError("Timed out after ${timeoutMs}ms waiting for $description")
        }
        delay(20)
    }
}
