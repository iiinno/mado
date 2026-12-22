import java.net.URI
import java.util.Properties

plugins { id("com.android.application") }

// 接続先はビルドのときに埋め込む。make apk が、動いている mado から受け取って渡す
val origin = providers.gradleProperty("origin").get().trimEnd('/')
val address = URI(origin)
val signing = rootProject.file("../data/android.properties").takeIf { it.exists() }?.let { f -> Properties().apply { f.inputStream().use(::load) } }

android {
    namespace = "jp.mado"
    compileSdk = 36
    defaultConfig {
        applicationId = "jp.mado"
        minSdk = 30
        targetSdk = 36
        versionCode = providers.gradleProperty("build").getOrElse("1").toInt()
        versionName = "1.0.$versionCode"
        buildConfigField("String", "ORIGIN", "\"$origin\"")
        buildConfigField("String", "CONTROL", "\"${providers.gradleProperty("control").getOrElse("")}\"")
        manifestPlaceholders["host"] = address.host
        manifestPlaceholders["port"] = address.port.toString()
    }
    buildFeatures { buildConfig = true }
    signingConfigs {
        if (signing != null) create("own") {
            storeFile = rootProject.file("../data/android.jks")
            storePassword = signing.getProperty("password")
            keyAlias = "mado"
            keyPassword = signing.getProperty("password")
        }
    }
    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "rules.pro")
            signingConfig = signingConfigs.findByName("own")
            ndk { abiFilters += providers.gradleProperty("abi").getOrElse("arm64-v8a") } // エミュレーターでは -Pabi=x86_64
        }
        debug {
            applicationIdSuffix = ".test"
            // -Pshrink=1 で、配布版と同じ削り方をした試験用を作る
            isMinifyEnabled = providers.gradleProperty("shrink").isPresent
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "rules.pro")
        }
    }
    packaging { jniLibs { useLegacyPackaging = true } } // APKを小さくする
    compileOptions { sourceCompatibility = JavaVersion.VERSION_21; targetCompatibility = JavaVersion.VERSION_21 }
}

dependencies {
    implementation(files("libs/core.aar"))
    implementation("androidx.webkit:webkit:1.18.0")
}
