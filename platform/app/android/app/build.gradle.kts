// One game's Android app (docs/app.md#android). Everything of the game comes
// from its folder: APP_NAME, APP_VERSION and APP_BUILD from its <game>.mk,
// the icon and colour from its web/; and from scripts/app-bundle, run first:
// the screens and engine from its bundle, build/app/<game>/www, its native
// engine, build/engine/<game>, when the game has one, and the app's ID,
// the deployment's, from build/app/<game>/app-id.
// Two flavors: fdroid, the full app without any store's code, and play,
// which has Google Play's billing unless the game's app is free.
import java.awt.image.BufferedImage
import javax.imageio.ImageIO

plugins {
    id("com.android.application")
}

val game: String = providers.gradleProperty("game").orNull
    ?: throw GradleException("which game's app: -Pgame=<game>")
val repo: File = rootDir.resolve("../../..").canonicalFile
val folder: File = listOf("games", "extra").map { repo.resolve("$it/$game") }
    .firstOrNull { it.resolve("$game.mk").isFile }
    ?: throw GradleException("$game is not a game: no games/$game/$game.mk or extra/$game/$game.mk")
val mk: Map<String, String> = folder.resolve("$game.mk").readLines()
    .mapNotNull { Regex("^([A-Z_0-9]+) = (.*)$").find(it)?.destructured }
    .associate { (k, v) -> k to v }
fun setting(name: String): String = mk[name] ?: throw GradleException("$game.mk has no $name (docs/app.md)")
val bundle: File = repo.resolve("build/app/$game")
val appId: String = bundle.resolve("app-id").takeIf { it.isFile }?.readText()?.trim()
    ?: throw GradleException("no app ID for $game: APP_ID_$game in local.mk, or APP_ID, when scripts/app-bundle runs (docs/deployment.md#the-apps-ids)")
// The game's native engine (docs/app.md#the-native-engine): its server
// for each ABI as <abi>/libengine.so, when scripts/app-bundle made one;
// the WebAssembly engine stays out of the package then.
val jni: File = repo.resolve("build/engine/$game")
val native: Boolean = jni.resolve("arm64-v8a/libengine.so").isFile
// A free game's app (APP_FREE = yes, docs/app.md#a-free-app) has no store's
// code in either flavor: its play flavor takes the fdroid flavor's Store.
val free: Boolean = when (mk["APP_FREE"]) {
    null -> false
    "yes" -> true
    else -> throw GradleException("$game.mk: APP_FREE is yes or not set")
}

android {
    namespace = "jannie.app"
    compileSdk = 36
    buildToolsVersion = "36.1.0"
    defaultConfig {
        applicationId = appId
        minSdk = 24
        targetSdk = 36
        versionCode = setting("APP_BUILD").toInt()
        versionName = setting("APP_VERSION")
    }
    flavorDimensions += "store"
    productFlavors {
        create("fdroid") { dimension = "store" }
        create("play") { dimension = "store" }
    }
    if (free) sourceSets.getByName("play").java.directories.run { clear(); add("src/fdroid/java") }
    buildFeatures { buildConfig = true }
    buildTypes {
        getByName("release") {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"))
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    // The native engine is a program: the installer unpacks it, so that the
    // shell can run it, and it is stripped already.
    if (native) {
        packaging.jniLibs.useLegacyPackaging = true
        packaging.jniLibs.keepDebugSymbols += "**/libengine.so"
        androidResources.ignoreAssetsPatterns += listOf("!engine.wasm", "!wasm_exec.js", "!engine-worker.js")
    }
    // Reproducible for F-Droid: no build's own metadata in the package.
    dependenciesInfo {
        includeInApk = false
        includeInBundle = false
    }
}

dependencies {
    // It brings androidx.core, whose FileProvider shares the picture of Deel uitslag.
    implementation("androidx.webkit:webkit:1.18.0")
    // Google Play's billing, in the play flavor alone: F-Droid's has no store's code.
    if (!free) "playImplementation"("com.android.billingclient:billing:9.1.0")
}

// The game's name, colours and icon as resources.
abstract class GameRes : DefaultTask() {
    @get:Input abstract val appName: Property<String>
    @get:InputFile abstract val manifest: RegularFileProperty
    @get:InputFile abstract val icon: RegularFileProperty
    @get:InputFile abstract val maskable: RegularFileProperty
    @get:OutputDirectory abstract val outputDir: DirectoryProperty

    @TaskAction
    fun write() {
        val out = outputDir.get().asFile
        out.deleteRecursively()
        // Escaped for a string resource: XML, then Android's own quoting.
        val esc = appName.get().replace("\\", "\\\\").replace("&", "&amp;").replace("<", "&lt;")
            .replace("'", "\\'").replace("\"", "\\\"").replace(Regex("^([@?])"), "\\\\$1")
        // The maskable icon's corner is its background: the adaptive icon's too.
        val mask: BufferedImage = ImageIO.read(maskable.get().asFile)
        val bg = String.format("#%06X", mask.getRGB(0, 0) and 0xFFFFFF)
        val shell = Regex("\"background_color\"\\s*:\\s*\"(#[0-9A-Fa-f]{6})\"").find(manifest.get().asFile.readText())?.groupValues?.get(1)
            ?: throw GradleException("${manifest.get().asFile}: no background_color as #rrggbb")
        out.resolve("values").mkdirs()
        out.resolve("values/game.xml").writeText(
            "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<resources>\n" +
                "    <string name=\"app_name\">$esc</string>\n" +
                "    <color name=\"icon_bg\">$bg</color>\n" +
                "    <color name=\"shell_bg\">$shell</color>\n</resources>\n")
        out.resolve("drawable-nodpi").mkdirs()
        maskable.get().asFile.copyTo(out.resolve("drawable-nodpi/icon_fg.png"))
        out.resolve("mipmap-xxxhdpi").mkdirs()
        icon.get().asFile.copyTo(out.resolve("mipmap-xxxhdpi/ic_launcher.png"))
    }
}

val gameRes = tasks.register<GameRes>("gameRes") {
    appName.set(setting("APP_NAME"))
    manifest.set(folder.resolve("web/manifest.webmanifest"))
    icon.set(folder.resolve("web/icon-512.png"))
    maskable.set(folder.resolve("web/icon-maskable-512.png"))
    outputDir.set(layout.buildDirectory.dir("generated/gameRes"))
}

val checkBundle = tasks.register("checkBundle") {
    val index = bundle.resolve("www/index.html")
    val engine = bundle.resolve("www/engine.wasm")
    doLast {
        if (!index.isFile || !engine.isFile) throw GradleException("no bundle in $bundle: run scripts/app-bundle $game first")
    }
}
// A release talks to its server over https only: a bundle made for the
// emulator's checks (http://10.0.2.2) would play no table.
val checkReleaseBundle = tasks.register("checkReleaseBundle") {
    val config = bundle.resolve("www/app-config.js")
    doLast {
        if (!config.isFile || !config.readText().contains("server: \"https://")) {
            throw GradleException("$config has no https server: a release needs scripts/app-bundle $game without an http APP_SERVER")
        }
    }
}
tasks.configureEach {
    if (name.startsWith("pre") && name.endsWith("ReleaseBuild")) dependsOn(checkReleaseBundle)
}

androidComponents {
    onVariants { v ->
        v.sources.res?.addGeneratedSourceDirectory(gameRes, GameRes::outputDir)
        v.sources.assets?.addStaticSourceDirectory(bundle.path)
        if (native) v.sources.jniLibs?.addStaticSourceDirectory(jni.path)
    }
}
tasks.named("preBuild") { dependsOn(checkBundle) }
