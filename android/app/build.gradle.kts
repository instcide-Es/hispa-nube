plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

// Dirección del servidor que viene SUGERIDA de fábrica. NO se escribe en el repositorio: se pasa
// al compilar con -PhnUrl=... (o la variable de entorno HN_URL). Si no se pasa, queda vacía y el
// usuario la escribe en Ajustes. Así el código abierto no lleva la dirección de ninguna casa.
val urlDefecto = (project.findProperty("hnUrl") as String?) ?: System.getenv("HN_URL") ?: ""

android {
    namespace = "es.hispados.hispanube"
    compileSdk = 36

    defaultConfig {
        applicationId = "es.hispados.hispanube"
        minSdk = 26
        targetSdk = 35
        versionCode = 11
        versionName = "0.11"
        buildConfigField("String", "URL_DEFECTO", "\"$urlDefecto\"")
    }

    buildFeatures {
        buildConfig = true
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    testOptions {
        // Las pruebas de la lógica de copia corren en la JVM, sin móvil ni emulador.
        unitTests.isReturnDefaultValues = true
    }

    buildTypes {
        release {
            // Para la fase de pruebas se firma con la de depuración si no hay clave de release.
            isMinifyEnabled = false
        }
        debug {
            // El APK de depuración lo firma Android con su clave de depuración.
            isMinifyEnabled = false
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.13.1")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("com.google.android.material:material:1.12.0")
    implementation("androidx.activity:activity-ktx:1.9.3")
    implementation("androidx.work:work-runtime-ktx:2.9.1")
    implementation("androidx.lifecycle:lifecycle-runtime-ktx:2.8.7")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.8.1")
    // Escaneo de QR (login por QR): ZXing embebido (Apache-2.0).
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")

    // Pruebas de la lógica de copia (JVM). org.json real, porque el del SDK de pruebas va vacío.
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.json:json:20240303")
}
