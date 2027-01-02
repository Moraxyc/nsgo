plugins {
    id("com.android.application") version "8.13.2"
}

android {
    namespace = "dev.oneo.nsgo.embedhost"
    compileSdk = 36
    defaultConfig {
        applicationId = "dev.oneo.nsgo.embedhost"
        minSdk = 28
        targetSdk = 36
        versionCode = 1
        versionName = "0.1.0"
    }
    sourceSets.getByName("main") {
        manifest.srcFile("AndroidManifest.xml")
        java.setSrcDirs(listOf("src"))
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    // The runtime starts the app from the native library directory.
    packaging { jniLibs { useLegacyPackaging = true } }
}

dependencies {
    implementation(files("libs/Embedded.aar"))
}
