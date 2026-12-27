
plugins {
    id("java")
    id("org.jetbrains.kotlin.jvm") version "2.1.21"
    id("org.jetbrains.kotlin.plugin.serialization") version "2.1.21"
    id("org.jetbrains.intellij.platform")
    id("org.jetbrains.changelog") version "2.5.0"
}

group = providers.gradleProperty("pluginGroup").get()
version = providers.gradleProperty("pluginVersion").get()

repositories {
    mavenCentral()
    intellijPlatform {
        defaultRepositories()
    }
}

dependencies {
    intellijPlatform {
        intellijIdea(providers.gradleProperty("platformVersion").get())
        bundledPlugin("com.intellij.modules.jcef")
        pluginVerifier()
        zipSigner()
    }

    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.8.0")
    implementation("org.apache.commons:commons-compress:1.27.1")

    testImplementation(kotlin("test"))
    testImplementation("org.junit.jupiter:junit-jupiter:5.11.4")
    testImplementation("junit:junit:4.13.2")
    testRuntimeOnly("org.junit.platform:junit-platform-launcher:1.11.4")
}

kotlin {
    jvmToolchain(21)
}

sourceSets {
    main {
        resources.srcDir(layout.buildDirectory.dir("webview"))
        kotlin.srcDir(layout.buildDirectory.dir("generated/pegg"))
    }
}

intellijPlatform {
    pluginConfiguration {
        id = "dev.pegg.ide"
        name = "Pegg"
        version = providers.gradleProperty("pluginVersion").get()
        description = """
            <p>Pegg brings the Pegg AI coding agent into every JetBrains IDE.</p>
            <p>Chat, tools, sessions, subagents, plans, permissions, attachments, voice input,
            and editor actions are driven by the local Pegg binary over the Agent Client Protocol.</p>
        """.trimIndent()
        vendor {
            name = "Pegg"
            url = "https://pegg.dev"
        }
        ideaVersion {
            sinceBuild = "253.1"
            untilBuild = provider { null }
        }
    }
}

val generateBuildInfo by tasks.registering {
    val pluginVersion = providers.gradleProperty("pluginVersion")
    val outputDir = layout.buildDirectory.dir("generated/pegg")
    inputs.property("pluginVersion", pluginVersion.get())
    outputs.dir(outputDir)
    doLast {
        val escaped = pluginVersion.get().replace("\\", "\\\\").replace("\"", "\\\"")
        val file = outputDir.get().asFile.resolve("dev/pegg/intellij/BuildInfo.kt")
        file.parentFile.mkdirs()
        file.writeText(
            """
            package dev.pegg.intellij

            object BuildInfo {
                const val VERSION: String = "$escaped"
            }
            """.trimIndent() + "\n",
        )
    }
}

val buildWebview by tasks.registering(Exec::class) {
    workingDir = projectDir
    commandLine("node", "build-webview.mjs")
    inputs.dir(layout.projectDirectory.dir("webview"))
    inputs.dir(layout.projectDirectory.dir("../chat-ui/src"))
    inputs.file(layout.projectDirectory.file("build-webview.mjs"))
    outputs.dir(layout.buildDirectory.dir("webview"))
}

tasks.named<ProcessResources>("processResources") {
    dependsOn(buildWebview)
}

tasks.named("compileKotlin") {
    dependsOn(generateBuildInfo)
}

tasks.test {
    useJUnitPlatform {
        excludeTags("e2e")
    }
    systemProperty("java.awt.headless", "true")
}

val e2eTest by tasks.registering(Test::class) {
    description = "Runs IntelliJ end-to-end tests against the real pegg binary and fixture LLM"
    group = "verification"
    useJUnitPlatform {
        includeTags("e2e")
    }
    outputs.upToDateWhen { false }
    shouldRunAfter(tasks.test)
    dependsOn(tasks.named("testClasses"))
    systemProperty("java.awt.headless", "true")
}

gradle.projectsEvaluated {
    val testTask = tasks.named<Test>("test").get()
    val e2eTask = tasks.named<Test>("e2eTest").get()
    e2eTask.testClassesDirs = testTask.testClassesDirs
    e2eTask.classpath = testTask.classpath.filter { !it.name.contains("testFramework") }
    e2eTask.jvmArgs = testTask.jvmArgs
    e2eTask.systemProperties = mapOf("java.awt.headless" to "true")
    e2eTask.workingDir = testTask.workingDir
    e2eTask.environment.putAll(testTask.environment)
    listOf("instrumentTestCode", "prepareTest").forEach { name ->
        tasks.findByName(name)?.let { e2eTask.dependsOn(it) }
    }
}

tasks.named<JavaExec>("runIde") {
    jvmArgs("-Didea.auto.reload.plugins=false")
}
