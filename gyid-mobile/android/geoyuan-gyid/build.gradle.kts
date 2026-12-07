// geoyuan-gyid/build.gradle.kts
// Android GyID SDK — 纯模块，宿主 App include 本 gradle 子模块即可

plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "com.geoyuan.gyid"
    compileSdk = 34

    defaultConfig {
        minSdk = 26          // Android 8.0 — Play Integrity API + FusedLocation 稳定
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
        consumerProguardFiles("consumer-rules.pro")
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
    buildFeatures {
        buildConfig = true
    }
}

dependencies {
    // ✅ 必须 — Play Integrity API（硬件级设备可信证明）
    implementation("com.google.android.play:integrity:1.5.0")

    // ✅ 必须 — FusedLocationProviderClient
    implementation("com.google.android.gms:play-services-location:21.2.0")

    // ✅ 必须 — OKHttp（网络层）
    implementation("com.squareup.okhttp3:okhttp:4.12.0")

    // ✅ 必须 — Kotlin Coroutines
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.8.1")

    // ✅ 必须 — AndroidX Core / ExifInterface
    implementation("androidx.core:core-ktx:1.13.1")
    implementation("androidx.exifinterface:exifinterface:1.3.7")

    // 测试
    testImplementation("junit:junit:4.13.2")
}
