# Keep rules of the release build (R8: minifyEnabled in build.gradle), added to the ones the libraries bring themselves
# (consumer rules of Capacitor, OneSignal, ML Kit...).

# Capacitor creates the plugins by class name (assets/capacitor.plugins.json, MainActivity) and calls their methods by
# reflection, from their annotations: the ones of the app and of the npm packages keep their names and members.
-keepattributes RuntimeVisibleAnnotations,RuntimeVisibleParameterAnnotations,AnnotationDefault
-keep @com.getcapacitor.annotation.CapacitorPlugin class * { *; }
-keep class * extends com.getcapacitor.Plugin { *; }
-keepclassmembers class * {
    @com.getcapacitor.PluginMethod public <methods>;
    @com.getcapacitor.annotation.PermissionCallback <methods>;
    @com.getcapacitor.annotation.ActivityCallback <methods>;
}

# What the page of the WebView calls.
-keepclassmembers class * {
    @android.webkit.JavascriptInterface <methods>;
}

# Readable stack traces once mapped (app/build/outputs/mapping/release/mapping.txt, uploaded with the bundle).
-keepattributes SourceFile,LineNumberTable
-renamesourcefileattribute SourceFile

# The barcode scanner (ionbarcode-android) annotates its models for Gson without bringing it, nor using it: the annotation
# is absent from the debug build too.
-dontwarn com.google.gson.annotations.SerializedName
