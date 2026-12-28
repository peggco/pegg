package dev.pegg.intellij.chat

import dev.pegg.intellij.acp.ACP_JSON
import dev.pegg.intellij.acp.SlashCommand
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CommandSupportTest {

    private fun meta(
        command: Boolean = true,
        requiresSession: Boolean = true,
        allowIdle: Boolean = true,
        allowRunning: Boolean = true,
    ): JsonObject = buildJsonObject {
        if (command) put("com.pegg/command", true)
        put("com.pegg/source", "builtin")
        put("com.pegg/requiresSession", requiresSession)
        put("com.pegg/allowIdle", allowIdle)
        put("com.pegg/allowRunning", allowRunning)
    }

    private fun command(
        name: String = "rename",
        meta: JsonObject? = meta(),
    ): SlashCommand = SlashCommand(name = name, description = "Rename the session", meta = meta)

    @Test
    fun `parses marked slash commands and keeps the first token as name`() {
        val commands = listOf(command(), SlashCommand("review", "Review skill"))
        val parsed = CommandSupport.parse("  /rename  New title  ", commands)
        assertEquals("rename", parsed?.name)
        assertEquals("New title", parsed?.args)

        val empty = CommandSupport.parse("/rename", commands)
        assertEquals("rename", empty?.name)
        assertEquals("", empty?.args)
    }

    @Test
    fun `ignores unmarked skills and unknown or malformed commands`() {
        val commands = listOf(command(), SlashCommand("review", "Review skill"))
        assertNull(CommandSupport.parse("/review fix this", commands))
        assertNull(CommandSupport.parse("/renamefoo title", commands))
        assertNull(CommandSupport.parse("/unknown", commands))
        assertNull(CommandSupport.parse("/", commands))
        assertNull(CommandSupport.parse("rename title", commands))
    }

    @Test
    fun `checks command availability flags`() {
        val rename = command()
        assertNull(CommandSupport.availabilityError(rename, running = false, hasSession = true))
        assertNull(CommandSupport.availabilityError(rename, running = true, hasSession = true))
        assertEquals(
            "/rename requires an active session.",
            CommandSupport.availabilityError(rename, running = false, hasSession = false),
        )

        val runningOnly = command(meta = meta(allowIdle = false, allowRunning = true))
        assertEquals(
            "/rename can only run while Pegg is working.",
            CommandSupport.availabilityError(runningOnly, running = false, hasSession = true),
        )
        assertNull(CommandSupport.availabilityError(runningOnly, running = true, hasSession = true))

        val idleOnly = command(meta = meta(allowIdle = true, allowRunning = false))
        assertEquals(
            "/rename cannot run while Pegg is working.",
            CommandSupport.availabilityError(idleOnly, running = true, hasSession = true),
        )
    }

    @Test
    fun `decodes command metadata from available_commands_update wire shape`() {
        val encoded = """
            {
              "name": "rename",
              "description": "Rename the session",
              "_meta": {
                "com.pegg/command": true,
                "com.pegg/source": "builtin",
                "com.pegg/requiresSession": true,
                "com.pegg/allowIdle": true,
                "com.pegg/allowRunning": true
              }
            }
        """.trimIndent()
        val decoded = ACP_JSON.decodeFromString(SlashCommand.serializer(), encoded)
        assertTrue(decoded.isCommand)
        assertEquals("builtin", decoded.source)
        assertTrue(decoded.requiresSession)
        assertTrue(decoded.allowIdle)
        assertTrue(decoded.allowRunning)
        assertEquals(true, decoded.meta?.get("com.pegg/command")?.jsonPrimitive?.content?.toBoolean())
    }
}
