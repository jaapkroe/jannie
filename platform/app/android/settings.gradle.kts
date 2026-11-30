// The apps' Android project (docs/app.md#android): one shell for every game's
// app, the game chosen with -Pgame=<game>.
pluginManagement {
    repositories {
        google()
        mavenCentral()
    }
}
dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}
rootProject.name = "jannie-app"
include(":app")
