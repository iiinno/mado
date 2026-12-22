# Goの側から名前で呼ばれる
-keep class go.** { *; }
-keep class jp.mado.core.** { *; }
-keep class * implements jp.mado.core.Host { *; }
