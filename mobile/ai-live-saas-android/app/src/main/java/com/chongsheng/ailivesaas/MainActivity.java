package com.chongsheng.ailivesaas;

import android.Manifest;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.media.AudioDeviceInfo;
import android.media.AudioManager;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.PowerManager;
import android.provider.Settings;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.WindowManager;
import android.webkit.JavascriptInterface;
import android.webkit.PermissionRequest;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;

import org.json.JSONObject;

public class MainActivity extends Activity {
    private static final String DOUYIN_PACKAGE = "com.ss.android.ugc.aweme";
    private static final String APP_VERSION = "1.0.0";

    private WebView webView;
    private boolean usbRouteForced = false;
    private int prevAudioMode = AudioManager.MODE_NORMAL;
    private LinearLayout setupOverlay;
    private EditText setupInput;
    private SharedPreferences prefs;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        prefs = getSharedPreferences("ai_live_shell", MODE_PRIVATE);

        FrameLayout root = new FrameLayout(this);
        root.setBackgroundColor(Color.parseColor("#070b17"));

        webView = createWebView();
        root.addView(webView, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT,
                ViewGroup.LayoutParams.MATCH_PARENT
        ));

        setupOverlay = createSetupOverlay();
        setupOverlay.setVisibility(View.GONE);
        root.addView(setupOverlay, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT,
                ViewGroup.LayoutParams.MATCH_PARENT
        ));

        setContentView(root);

        if (Build.VERSION.SDK_INT >= 33
                && checkSelfPermission("android.permission.POST_NOTIFICATIONS") != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{"android.permission.POST_NOTIFICATIONS"}, 1001);
        }

        boolean openSettings = getIntent() != null && getIntent().getBooleanExtra("open_settings", false);
        String savedUrl = prefs.getString("site_url", "");
        if (savedUrl.isEmpty() || openSettings) {
            showSetup();
        } else {
            webView.loadUrl(savedUrl);
        }
    }

    @Override
    protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        if (intent != null && intent.getBooleanExtra("open_settings", false)) {
            showSetup();
        }
    }

    private WebView createWebView() {
        WebView view = new WebView(this);
        view.setBackgroundColor(Color.parseColor("#070b17"));
        WebSettings settings = view.getSettings();
        settings.setJavaScriptEnabled(true);
        settings.setDomStorageEnabled(true);
        settings.setDatabaseEnabled(true);
        settings.setMediaPlaybackRequiresUserGesture(false);
        settings.setJavaScriptCanOpenWindowsAutomatically(true);
        settings.setAllowFileAccess(false);
        settings.setMixedContentMode(WebSettings.MIXED_CONTENT_ALWAYS_ALLOW);
        settings.setUserAgentString(settings.getUserAgentString() + " CSAILiveShell/" + APP_VERSION);

        view.setWebViewClient(new WebViewClient() {
            @Override
            public void onReceivedError(WebView v, WebResourceRequest request, WebResourceError error) {
                super.onReceivedError(v, request, error);
                if (request != null && request.isForMainFrame()) {
                    runOnUiThread(() -> {
                        toast("页面加载失败，请检查服务器地址或网络");
                        showSetup();
                    });
                }
            }
        });

        view.setWebChromeClient(new WebChromeClient() {
            @Override
            public void onPermissionRequest(final PermissionRequest request) {
                runOnUiThread(() -> request.grant(request.getResources()));
            }
        });

        view.addJavascriptInterface(new NativeBridge(), "CSAiLiveApp");
        return view;
    }

    private LinearLayout createSetupOverlay() {
        LinearLayout box = new LinearLayout(this);
        box.setOrientation(LinearLayout.VERTICAL);
        box.setGravity(Gravity.CENTER);
        box.setPadding(dp(28), dp(32), dp(28), dp(32));
        box.setBackgroundColor(Color.parseColor("#070b17"));
        box.setClickable(true);

        TextView title = new TextView(this);
        title.setText("崇胜 AI 直播");
        title.setTextColor(Color.WHITE);
        title.setTextSize(26);
        title.setTypeface(Typeface.DEFAULT_BOLD);
        title.setGravity(Gravity.CENTER);
        box.addView(title);

        TextView subtitle = new TextView(this);
        subtitle.setText("手机端原生壳 · 内录头 / 抖音手游录屏开播");
        subtitle.setTextColor(Color.parseColor("#a5b4fc"));
        subtitle.setTextSize(13);
        subtitle.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams subtitleLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        subtitleLp.topMargin = dp(8);
        box.addView(subtitle, subtitleLp);

        TextView desc = new TextView(this);
        desc.setText("请输入站点地址，例如：\nhttps://your-domain.com\n或局域网地址 http://192.168.1.100:8080\n保存后自动进入崇胜智播页面。");
        desc.setTextColor(Color.parseColor("#94a3b8"));
        desc.setTextSize(13);
        desc.setLineSpacing(dp(4), 1f);
        desc.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams descLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        descLp.topMargin = dp(18);
        descLp.bottomMargin = dp(18);
        box.addView(desc, descLp);

        setupInput = new EditText(this);
        setupInput.setHint("http://192.168.1.100:8080 或 https://域名");
        setupInput.setHintTextColor(Color.parseColor("#64748b"));
        setupInput.setTextColor(Color.WHITE);
        setupInput.setTextSize(14);
        setupInput.setSingleLine(true);
        setupInput.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        setupInput.setPadding(dp(14), dp(14), dp(14), dp(14));
        GradientDrawable inputBg = new GradientDrawable();
        inputBg.setColor(Color.parseColor("#111827"));
        inputBg.setCornerRadius(dp(12));
        inputBg.setStroke(dp(1), Color.parseColor("#334155"));
        setupInput.setBackground(inputBg);
        setupInput.setText(prefs.getString("site_url", ""));
        box.addView(setupInput, new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT));

        Button openBtn = new Button(this);
        openBtn.setText("保存并打开");
        openBtn.setTextColor(Color.WHITE);
        openBtn.setTextSize(15);
        openBtn.setAllCaps(false);
        openBtn.setTypeface(Typeface.DEFAULT_BOLD);
        GradientDrawable btnBg = new GradientDrawable();
        btnBg.setColor(Color.parseColor("#6366f1"));
        btnBg.setCornerRadius(dp(12));
        openBtn.setBackground(btnBg);
        openBtn.setOnClickListener(v -> {
            String raw = setupInput.getText().toString().trim();
            if (raw.isEmpty()) {
                toast("请输入站点地址");
                return;
            }
            loadSite(raw);
        });
        LinearLayout.LayoutParams btnLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, dp(48));
        btnLp.topMargin = dp(18);
        box.addView(openBtn, btnLp);

        TextView tip = new TextView(this);
        tip.setText("进入后登录账号并打开崇胜智播。开播时先开启内录头，再打开抖音开始手游/录屏直播，然后从最近任务切回本 App 保持播报。");
        tip.setTextColor(Color.parseColor("#64748b"));
        tip.setTextSize(12);
        tip.setLineSpacing(dp(3), 1f);
        tip.setGravity(Gravity.CENTER);
        LinearLayout.LayoutParams tipLp = new LinearLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT);
        tipLp.topMargin = dp(18);
        box.addView(tip, tipLp);
        return box;
    }

    private void showSetup() {
        if (setupInput != null) {
            setupInput.setText(prefs.getString("site_url", ""));
        }
        if (setupOverlay != null) {
            setupOverlay.setVisibility(View.VISIBLE);
        }
    }

    private void loadSite(String raw) {
        String full = normalizeSiteUrl(raw);
        prefs.edit().putString("site_url", full).apply();
        setupOverlay.setVisibility(View.GONE);
        webView.loadUrl(full);
    }

    private String normalizeSiteUrl(String raw) {
        String u = raw.trim();
        if (!u.startsWith("http://") && !u.startsWith("https://")) {
            u = "http://" + u;
        }
        while (u.endsWith("/")) {
            u = u.substring(0, u.length() - 1);
        }
        if (u.contains("/app/")) {
            return u;
        }
        return u + "/app/ai-live-saas";
    }

    private void openSettingsDialog() {
        EditText input = new EditText(this);
        input.setSingleLine(true);
        input.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        input.setText(prefs.getString("site_url", ""));
        input.setSelection(input.getText().length());
        new AlertDialog.Builder(this)
                .setTitle("服务器设置")
                .setView(input)
                .setNegativeButton("取消", null)
                .setPositiveButton("保存并打开", (dialog, which) -> {
                    String raw = input.getText().toString().trim();
                    if (!raw.isEmpty()) {
                        loadSite(raw);
                    }
                })
                .show();
    }

    private boolean isDouyinInstalledInternal() {
        try {
            return getPackageManager().getLaunchIntentForPackage(DOUYIN_PACKAGE) != null;
        } catch (Exception e) {
            return false;
        }
    }

    private int dp(int value) {
        return (int) (value * getResources().getDisplayMetrics().density + 0.5f);
    }

    private void toast(String message) {
        Toast.makeText(this, message, Toast.LENGTH_SHORT).show();
    }

    @Override
    public void onBackPressed() {
        if (setupOverlay != null && setupOverlay.getVisibility() == View.VISIBLE) {
            moveTaskToBack(true);
            return;
        }
        if (webView != null && webView.canGoBack()) {
            webView.goBack();
        } else {
            moveTaskToBack(true);
        }
    }

    @Override
    protected void onDestroy() {
        if (usbRouteForced) {
            restoreUsbRoute((AudioManager) getSystemService(Context.AUDIO_SERVICE));
        }
        if (isFinishing()) {
            stopService(new Intent(this, KeepAliveService.class));
        }
        super.onDestroy();
    }

    private class NativeBridge {
        @JavascriptInterface
        public void startKeepAlive() {
            runOnUiThread(() -> {
                Intent intent = new Intent(MainActivity.this, KeepAliveService.class);
                intent.setAction(KeepAliveService.ACTION_START);
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    startForegroundService(intent);
                } else {
                    startService(intent);
                }
            });
        }

        @JavascriptInterface
        public void stopKeepAlive() {
            runOnUiThread(() -> stopService(new Intent(MainActivity.this, KeepAliveService.class)));
        }

        @JavascriptInterface
        public String getDeviceStatus() {
            try {
                return buildAudioStatusJson();
            } catch (Exception e) {
                return "{}";
            }
        }

        @JavascriptInterface
        public String setUsbAudioRoute(boolean enable) {
            boolean ok = false;
            try {
                AudioManager am = (AudioManager) getSystemService(Context.AUDIO_SERVICE);
                if (am != null) {
                    if (enable) {
                        AudioDeviceInfo usbOutput = findUsbAudioDevice(am, false);
                        if (usbOutput != null) {
                            if (!usbRouteForced) {
                                prevAudioMode = am.getMode();
                            }
                            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                                // 通过通信设备路由强制指定 USB 声卡输出，再切到通信模式避免被听筒/扬声器抢占
                                am.setMode(AudioManager.MODE_IN_COMMUNICATION);
                                ok = am.setCommunicationDevice(usbOutput);
                                if (!ok) {
                                    am.setMode(prevAudioMode);
                                }
                            } else {
                                am.setMode(AudioManager.MODE_IN_COMMUNICATION);
                                am.setSpeakerphoneOn(false);
                                ok = true;
                            }
                            usbRouteForced = ok;
                        }
                    } else {
                        restoreUsbRoute(am);
                        ok = true;
                    }
                }
            } catch (Exception e) {
                ok = false;
            }
            JSONObject res = buildAudioStatusObject();
            try {
                res.put("ok", ok);
            } catch (Exception ignored) {
                // ignore
            }
            return res.toString();
        }

        @JavascriptInterface
        public boolean isDouyinInstalled() {
            return isDouyinInstalledInternal();
        }

        @JavascriptInterface
        public void openDouyin() {
            runOnUiThread(() -> {
                Intent launch = getPackageManager().getLaunchIntentForPackage(DOUYIN_PACKAGE);
                if (launch == null) {
                    toast("未检测到抖音 App，请先安装抖音");
                    return;
                }
                launch.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                startActivity(launch);
            });
        }

        @JavascriptInterface
        public void requestIgnoreBattery() {
            runOnUiThread(() -> {
                try {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
                        PowerManager pm = (PowerManager) getSystemService(Context.POWER_SERVICE);
                        if (pm != null && pm.isIgnoringBatteryOptimizations(getPackageName())) {
                            toast("已允许后台保活");
                            return;
                        }
                        Intent intent = new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS);
                        intent.setData(Uri.parse("package:" + getPackageName()));
                        startActivity(intent);
                    } else {
                        toast("当前系统无需单独设置");
                    }
                } catch (Exception e) {
                    try {
                        startActivity(new Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS));
                    } catch (Exception ignored) {
                        toast("请在系统设置中允许本 App 后台运行");
                    }
                }
            });
        }

        @JavascriptInterface
        public void openSettings() {
            runOnUiThread(MainActivity.this::openSettingsDialog);
        }

        @JavascriptInterface
        public String getVersion() {
            return APP_VERSION;
        }
    }

    private boolean isExternalAudioType(int type) {
        return type == AudioDeviceInfo.TYPE_WIRED_HEADSET
                || type == AudioDeviceInfo.TYPE_WIRED_HEADPHONES
                || type == AudioDeviceInfo.TYPE_USB_DEVICE
                || type == AudioDeviceInfo.TYPE_USB_HEADSET
                || type == AudioDeviceInfo.TYPE_USB_ACCESSORY
                || type == AudioDeviceInfo.TYPE_LINE_ANALOG
                || type == AudioDeviceInfo.TYPE_AUX_LINE;
    }

    private boolean isUsbAudioType(int type) {
        return type == AudioDeviceInfo.TYPE_USB_DEVICE
                || type == AudioDeviceInfo.TYPE_USB_HEADSET
                || type == AudioDeviceInfo.TYPE_USB_ACCESSORY;
    }

    private AudioDeviceInfo findUsbAudioDevice(AudioManager am, boolean input) {
        if (am == null) return null;
        int direction = input ? AudioManager.GET_DEVICES_INPUTS : AudioManager.GET_DEVICES_OUTPUTS;
        for (AudioDeviceInfo device : am.getDevices(direction)) {
            if (isUsbAudioType(device.getType())) {
                return device;
            }
        }
        return null;
    }

    private String buildAudioStatusJson() {
        return buildAudioStatusObject().toString();
    }

    private JSONObject buildAudioStatusObject() {
        JSONObject obj = new JSONObject();
        try {
            AudioManager am = (AudioManager) getSystemService(Context.AUDIO_SERVICE);
            boolean externalInput = false;
            boolean externalOutput = false;
            boolean usbInput = false;
            boolean usbOutput = false;
            String inputName = "";
            String outputName = "";
            String usbInputName = "";
            String usbOutputName = "";
            if (am != null) {
                for (AudioDeviceInfo device : am.getDevices(AudioManager.GET_DEVICES_INPUTS)) {
                    if (isExternalAudioType(device.getType())) {
                        externalInput = true;
                        if (inputName.isEmpty()) {
                            inputName = String.valueOf(device.getProductName());
                        }
                    }
                    if (isUsbAudioType(device.getType())) {
                        usbInput = true;
                        if (usbInputName.isEmpty()) {
                            usbInputName = String.valueOf(device.getProductName());
                        }
                    }
                }
                for (AudioDeviceInfo device : am.getDevices(AudioManager.GET_DEVICES_OUTPUTS)) {
                    if (isExternalAudioType(device.getType())) {
                        externalOutput = true;
                        if (outputName.isEmpty()) {
                            outputName = String.valueOf(device.getProductName());
                        }
                    }
                    if (isUsbAudioType(device.getType())) {
                        usbOutput = true;
                        if (usbOutputName.isEmpty()) {
                            usbOutputName = String.valueOf(device.getProductName());
                        }
                    }
                }
            }
            int volume = am != null ? am.getStreamVolume(AudioManager.STREAM_MUSIC) : 0;
            int maxVolume = am != null ? am.getStreamMaxVolume(AudioManager.STREAM_MUSIC) : 0;
            obj.put("externalInput", externalInput);
            obj.put("externalOutput", externalOutput);
            obj.put("inputName", inputName);
            obj.put("outputName", outputName);
            obj.put("usbInput", usbInput);
            obj.put("usbOutput", usbOutput);
            obj.put("usbInputName", usbInputName);
            obj.put("usbOutputName", usbOutputName);
            obj.put("usbRouted", usbRouteForced);
            obj.put("mediaVolume", volume);
            obj.put("maxVolume", maxVolume);
        } catch (Exception ignored) {
            // 返回已填充字段
        }
        return obj;
    }

    private void restoreUsbRoute(AudioManager am) {
        if (am == null) return;
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                am.clearCommunicationDevice();
            }
        } catch (Exception ignored) {
            // ignore
        }
        try {
            am.setMode(prevAudioMode);
        } catch (Exception ignored) {
            // ignore
        }
        usbRouteForced = false;
    }
}
