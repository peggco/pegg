package dev.pegg.intellij.chat

import dev.pegg.intellij.acp.SlashCommand

data class ParsedSlashCommand(
    val command: SlashCommand,
    val name: String,
    val args: String,
)

object CommandSupport {
    private val pattern = Regex("^/(\\S+)(?:\\s+([\\s\\S]*))?$")

    fun isSlashCommand(command: SlashCommand): Boolean = command.isCommand

    fun parse(input: String, commands: List<SlashCommand>): ParsedSlashCommand? {
        val trimmed = input.trim()
        if (!trimmed.startsWith("/")) return null
        val match = pattern.matchEntire(trimmed) ?: return null
        val name = match.groupValues[1]
        val args = match.groupValues[2].trim()
        val command = commands.firstOrNull { it.isCommand && it.name == name } ?: return null
        return ParsedSlashCommand(command, command.name, args)
    }

    fun availabilityError(command: SlashCommand, running: Boolean, hasSession: Boolean): String? {
        if (command.requiresSession && !hasSession) {
            return "/${command.name} requires an active session."
        }
        if (running && !command.allowRunning) {
            return "/${command.name} cannot run while Pegg is working."
        }
        if (!running && !command.allowIdle) {
            return "/${command.name} can only run while Pegg is working."
        }
        return null
    }
}
