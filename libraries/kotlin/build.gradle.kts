// Privatize API client for Kotlin and Java (JVM 11+). Runtime: the JDK and the Kotlin standard library, nothing else.
// Not published: there is deliberately no publishing repository below. `gradle publishToMavenLocal` is for local use.
import org.jetbrains.kotlin.gradle.dsl.JvmTarget

plugins {
    kotlin("jvm") version "2.1.0"
    `java-library`
    `maven-publish`
}

group = "app.privatize"
version = "0.1.0"

repositories { mavenCentral() }

dependencies {
    // Test-only: kotlin.test on JUnit 5. Nothing here ships with the library.
    testImplementation(kotlin("test"))
    testImplementation("org.junit.jupiter:junit-jupiter:5.11.4")
    testRuntimeOnly("org.junit.platform:junit-platform-launcher:1.11.4")
}

java {
    sourceCompatibility = JavaVersion.VERSION_11
    targetCompatibility = JavaVersion.VERSION_11
    withSourcesJar()
    withJavadocJar()
}

kotlin {
    compilerOptions {
        jvmTarget.set(JvmTarget.JVM_11)
        freeCompilerArgs.add("-Xjdk-release=11")
    }
}

tasks.test {
    useJUnitPlatform()
    // Integration tests run only with PRIVATIZE_INTEGRATION=1 (see README).
    environment("PRIVATIZE_INTEGRATION", System.getenv("PRIVATIZE_INTEGRATION") ?: "")
}

publishing {
    publications {
        create<MavenPublication>("maven") {
            artifactId = "privatize-kotlin"
            from(components["java"])
            pom {
                name.set("Privatize API client for Kotlin")
                description.set("Name the companies behind an address, check links privately, read company profiles. No dependencies.")
                url.set("https://github.com/theokayco/privatize")
                licenses {
                    license {
                        name.set("MIT License")
                        url.set("https://opensource.org/licenses/MIT")
                    }
                }
                developers {
                    developer {
                        id.set("theokayco")
                        name.set("The Okay Company")
                    }
                }
                scm {
                    url.set("https://github.com/theokayco/privatize")
                    connection.set("scm:git:https://github.com/theokayco/privatize.git")
                }
            }
        }
    }
    // No repositories { } block on purpose: nothing is published yet.
}
