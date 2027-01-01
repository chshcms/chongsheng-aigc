# WebView JavaScript bridge must keep annotated methods.
-keepclassmembers class com.chongsheng.ailivesaas.MainActivity$NativeBridge {
    @android.webkit.JavascriptInterface <methods>;
}
