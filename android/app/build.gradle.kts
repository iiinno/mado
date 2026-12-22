import java.net.URI
import java.util.Properties

plugins { id("com.android.application") }

// 接続先は、PCのmadoがAPKを渡すときに書き足す (apk.go)。エミュレーターで試すときだけ -Porigin で埋め込む
val origin = providers.gradleProperty("origin").getOrElse("").trimEnd('/')
val address = origin.ifEmpty { null }?.let(::URI)
val signing = rootProject.file("../data/android.properties").takeIf { it.exists() }?.let { f -> Properties().apply { f.inputStream().use(::load) } }

android {
    namespace = "jp.mado"
    compileSdk = 36
    defaultConfig {
        applicationId = "jp.mado"
        minSdk = 30
        targetSdk = 36
        versionCode = providers.gradleProperty("build").getOrElse("1").toInt()
        versionName = providers.gradleProperty("name").getOrElse("dev")
        buildConfigField("String", "ORIGIN", "\"$origin\"")
        buildConfigField("String", "CONTROL", "\"${providers.gradleProperty("control").getOrElse("")}\"")
        manifestPlaceholders["host"] = address?.host ?: "*.ts.net"
        manifestPlaceholders["port"] = (address?.port ?: 8600).toString()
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
