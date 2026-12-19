package com.quests.hud

import android.annotation.SuppressLint
import android.app.Activity
import android.app.DownloadManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.Environment
import android.util.Base64
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.JavascriptInterface
import android.webkit.URLUtil
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Toast
import androidx.activity.result.contract.ActivityResultContracts
import androidx.fragment.app.Fragment
import com.quests.hud.data.PrefsStore
import com.quests.hud.databinding.FragmentWebHubBinding
import org.json.JSONObject

/** SPA gestures belong to the page; only its start boundary opens native settings. */
class WebHubFragment : Fragment() {

    private var _binding: FragmentWebHubBinding? = null
    private val binding get() = _binding!!
    private var fileChooserCallback: ValueCallback<Array<Uri>>? = null
    private var pendingExportBytes: ByteArray? = null
    private var pendingExportName: String? = null

    /** Base URL the WebView last loaded; a different one in prefs means the
     * server address was changed in settings and the page must be reloaded —
     * otherwise it keeps talking to the old host (e.g. a Tailscale IP that's
     * unreachable without Tailscale → ERR_TIMED_OUT). */
    private var loadedBase: String? = null

    private val fileChooserLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        val callback = fileChooserCallback
        fileChooserCallback = null
        if (callback == null) return@registerForActivityResult
        if (result.resultCode != Activity.RESULT_OK) {
            callback.onReceiveValue(null)
            return@registerForActivityResult
        }
        val uris = WebChromeClient.FileChooserParams.parseResult(result.resultCode, result.data)
        callback.onReceiveValue(uris)
    }

    private val saveDocumentLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        val bytes = pendingExportBytes
        val name = pendingExportName ?: "export"
        pendingExportBytes = null
        pendingExportName = null
        val ctx = context ?: return@registerForActivityResult
        if (bytes == null) return@registerForActivityResult
        if (result.resultCode != Activity.RESULT_OK) {
            Toast.makeText(ctx, getString(R.string.download_cancelled), Toast.LENGTH_SHORT).show()
            return@registerForActivityResult
        }
        val uri = result.data?.data
        if (uri == null) {
            Toast.makeText(ctx, getString(R.string.download_failed, "no target URI"), Toast.LENGTH_LONG).show()
            return@registerForActivityResult
        }
        try {
            ctx.contentResolver.openOutputStream(uri)?.use { it.write(bytes) }
                ?: throw IllegalStateException("Cannot open output stream")
            Toast.makeText(ctx, getString(R.string.download_saved, name), Toast.LENGTH_SHORT).show()
        } catch (e: Exception) {
            Toast.makeText(ctx, getString(R.string.download_failed, e.message ?: ""), Toast.LENGTH_LONG).show()
        }
    }

    override fun onCreateView(
        inflater: LayoutInflater,
        container: ViewGroup?,
        savedInstanceState: Bundle?,
    ): View {
        _binding = FragmentWebHubBinding.inflate(inflater, container, false)
        return binding.root
    }

    @SuppressLint("SetJavaScriptEnabled")
    override fun onViewCreated(view: View, savedInstanceState: Bundle?) {
        super.onViewCreated(view, savedInstanceState)

        val webView = binding.spaWebView
        webView.settings.javaScriptEnabled = true
        webView.settings.domStorageEnabled = true
        // This WebView's HTTP cache survives across app runs and can pin an
        // old bundle from a previous debug install — e.g. one predating the
        // questsNav hook this fragment depends on. Always revalidate.
        webView.settings.cacheMode = android.webkit.WebSettings.LOAD_NO_CACHE
        webView.clearCache(true)

        webView.webViewClient = object : WebViewClient() {
            override fun onPageFinished(view: WebView?, url: String?) {
                super.onPageFinished(view, url)
                injectBlobDownloadHook(view)
                maybeProvisionDeviceToken(view)
            }
        }

        webView.webChromeClient = object : WebChromeClient() {
            override fun onShowFileChooser(
                view: WebView?,
                callback: ValueCallback<Array<Uri>>?,
                params: FileChooserParams?,
            ): Boolean {
                fileChooserCallback?.onReceiveValue(null)
                fileChooserCallback = callback
                val intent = params?.createIntent() ?: return false
                return try {
                    fileChooserLauncher.launch(intent)
                    true
                } catch (e: Exception) {
                    fileChooserCallback = null
                    callback?.onReceiveValue(null)
                    Toast.makeText(
                        context,
                        getString(R.string.file_chooser_error, e.message ?: ""),
                        Toast.LENGTH_SHORT,
                    ).show()
                    false
                }
            }
        }

        webView.setDownloadListener { url, userAgent, contentDisposition, mimeType, _ ->
            if (url.startsWith("blob:") || url.startsWith("data:")) {
                // Blob/data downloads are intercepted by injectBlobDownloadHook;
                // handle stray data: URLs directly if they arrive here.
                if (url.startsWith("data:")) {
                    val filename = URLUtil.guessFileName(url, contentDisposition, mimeType)
                    saveDataUrlToDownloads(url, filename, mimeType)
                }
                return@setDownloadListener
            }
            enqueueHttpDownload(url, userAgent, contentDisposition, mimeType)
        }

        webView.addJavascriptInterface(AndroidBridge(), "QuestsAndroid")
    }

    override fun onResume() {
        super.onResume()
        val landingTab = HubNav.pendingTab ?: HubNav.TAB_JOURNAL
        val questId = HubNav.pendingQuestId
        HubNav.pendingTab = null
        HubNav.pendingQuestId = null

        val base = PrefsStore(requireContext()).apiBase?.trim()?.trimEnd('/')
        if (base.isNullOrBlank()) return

        if (questId != null && questId > 0) {
            loadedBase = base
            HubNav.reloadRequested = false
            binding.spaWebView.loadUrl("$base/?quest=$questId")
        } else if (base != loadedBase || HubNav.reloadRequested) {
            HubNav.reloadRequested = false
            loadedBase = base
            binding.spaWebView.loadUrl(if (landingTab == HubNav.TAB_JOURNAL) base else "$base/?tab=$landingTab")
        } else {
            setTab(landingTab)
        }
    }

    fun handleBack(): Boolean {
        val webView = _binding?.spaWebView ?: return false
        if (webView.canGoBack()) {
            webView.goBack()
            return true
        }
        return false
    }

    private fun enqueueHttpDownload(
        url: String,
        userAgent: String,
        contentDisposition: String,
        mimeType: String,
    ) {
        val ctx = context ?: return
        try {
            val filename = URLUtil.guessFileName(url, contentDisposition, mimeType)
            val request = DownloadManager.Request(Uri.parse(url)).apply {
                setMimeType(mimeType.ifBlank { null })
                val cookie = CookieManager.getInstance().getCookie(url)
                if (!cookie.isNullOrBlank()) addRequestHeader("Cookie", cookie)
                if (userAgent.isNotBlank()) addRequestHeader("User-Agent", userAgent)
                setTitle(filename)
                setDescription(getString(R.string.download_in_progress))
                setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED)
                setDestinationInExternalPublicDir(Environment.DIRECTORY_DOWNLOADS, filename)
            }
            val dm = ctx.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager
            dm.enqueue(request)
            Toast.makeText(ctx, getString(R.string.download_started, filename), Toast.LENGTH_SHORT).show()
        } catch (e: Exception) {
            Toast.makeText(ctx, getString(R.string.download_failed, e.message ?: ""), Toast.LENGTH_LONG).show()
        }
    }

    private fun saveDataUrlToDownloads(dataUrl: String, filename: String, mimeType: String?) {
        val ctx = context ?: return
        val safeName = filename.ifBlank { "quests-export-${System.currentTimeMillis()}" }
            .replace(Regex("[\\\\/:*?\"<>|]"), "_")
        try {
            val commaIndex = dataUrl.indexOf(',')
            if (commaIndex <= 0) throw IllegalArgumentException("Invalid data URL")
            val header = dataUrl.substring(5, commaIndex)
            val isBase64 = header.endsWith(";base64")
            val resolvedMime = mimeType?.takeIf { it.isNotBlank() }
                ?: header.removeSuffix(";base64").ifBlank { "application/octet-stream" }
            val payload = dataUrl.substring(commaIndex + 1)
            val bytes = if (isBase64) {
                Base64.decode(payload, Base64.DEFAULT)
            } else {
                Uri.decode(payload).toByteArray(Charsets.UTF_8)
            }

            pendingExportBytes = bytes
            pendingExportName = safeName
            activity?.runOnUiThread {
                try {
                    val intent = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        type = resolvedMime
                        putExtra(Intent.EXTRA_TITLE, safeName)
                    }
                    saveDocumentLauncher.launch(intent)
                } catch (e: Exception) {
                    pendingExportBytes = null
                    pendingExportName = null
                    Toast.makeText(ctx, getString(R.string.download_failed, e.message ?: ""), Toast.LENGTH_LONG).show()
                }
            }
        } catch (e: Exception) {
            pendingExportBytes = null
            pendingExportName = null
            activity?.runOnUiThread {
                Toast.makeText(ctx, getString(R.string.download_failed, e.message ?: ""), Toast.LENGTH_LONG).show()
            }
        }
    }

    private fun injectBlobDownloadHook(webView: WebView?) {
        if (webView == null) return
        val script = """
            (function() {
              if (window.__questsBlobHook) return;
              window.__questsBlobHook = true;
              document.addEventListener('click', function(e) {
                var a = e.target && e.target.closest ? e.target.closest('a[download], a[href^="blob:"], a[href^="data:"]') : null;
                if (!a) return;
                var href = a.getAttribute('href') || '';
                if (!href.startsWith('blob:') && !href.startsWith('data:')) return;
                var name = a.getAttribute('download') || 'export';
                if (href.startsWith('data:')) {
                  e.preventDefault();
                  window.QuestsAndroid && window.QuestsAndroid.saveDataUrl(href, name, '');
                  return;
                }
                e.preventDefault();
                fetch(href).then(function(r) {
                  var mime = r.headers.get('content-type') || '';
                  return r.blob().then(function(blob) {
                    var reader = new FileReader();
                    reader.onloadend = function() {
                      if (typeof reader.result === 'string' && window.QuestsAndroid) {
                        window.QuestsAndroid.saveDataUrl(reader.result, name, mime || blob.type || '');
                      }
                    };
                    reader.readAsDataURL(blob);
                  });
                }).catch(function() {});
              }, true);
            })();
        """.trimIndent()
        webView.evaluateJavascript(script, null)
    }

    private fun maybeProvisionDeviceToken(webView: WebView?) {
        if (webView == null) return
        val ctx = context ?: return
        val prefs = PrefsStore(ctx)
        // Only auto-mint when no token is saved yet. Uses the WebView's already
        // authenticated session cookie and sends a stable device_id so the server
        // rotates this device's row instead of creating duplicates.
        if (!prefs.apiToken.isNullOrBlank()) return
        val deviceId = JSONObject.quote(prefs.deviceId)
        val deviceName = JSONObject.quote("Android (${android.os.Build.MODEL})")
        val script = """
            (function() {
              if (window.__questsTokenCheck) return;
              window.__questsTokenCheck = true;
              fetch('/api/auth/state', { credentials: 'same-origin' })
                .then(function(r) { return r.ok ? r.json() : null; })
                .then(function(st) {
                  if (!st || !st.auth_required || !st.authenticated) return;
                  return fetch('/api/tokens', {
                    method: 'POST',
                    credentials: 'same-origin',
                    headers: { 'Content-Type': 'application/json' },
                    body: JSON.stringify({
                      name: $deviceName,
                      kind: 'android',
                      description: 'Автовыпуск из Android-приложения',
                      device_id: $deviceId,
                      ttl_days: 90
                    })
                  });
                })
                .then(function(r) { return r && r.ok ? r.json() : null; })
                .then(function(data) {
                  if (data && data.token && window.QuestsAndroid && window.QuestsAndroid.saveApiToken) {
                    window.QuestsAndroid.saveApiToken(data.token);
                  }
                })
                .catch(function() {});
            })();
        """.trimIndent()
        webView.evaluateJavascript(script, null)
    }

    private inner class AndroidBridge {
        @JavascriptInterface
        fun openSettings() {
            // JS bridge calls arrive on WebView's background thread.
            activity?.runOnUiThread {
                if (_binding != null) (activity as? HubActivity)?.goToSettings()
            }
        }

        @JavascriptInterface
        fun saveDataUrl(dataUrl: String, filename: String, mimeType: String) {
            saveDataUrlToDownloads(dataUrl, filename, mimeType)
        }

        @JavascriptInterface
        fun saveApiToken(token: String) {
            val clean = token.trim()
            if (clean.isEmpty()) return
            val ctx = context ?: return
            PrefsStore(ctx).apiToken = clean
        }

        @JavascriptInterface
        fun getDeviceId(): String = context?.let { PrefsStore(it).deviceId } ?: ""

        @JavascriptInterface
        fun getDeviceName(): String = "Android (${android.os.Build.MODEL})"
    }

    private fun setTab(tab: String) {
        binding.spaWebView.evaluateJavascript(
            "window.questsNav && window.questsNav.setTab(${JSONObject.quote(tab)});",
            null,
        )
    }

    override fun onDestroyView() {
        // A recreated view gets a fresh, empty WebView — load it again.
        fileChooserCallback?.onReceiveValue(null)
        fileChooserCallback = null
        binding.spaWebView.removeJavascriptInterface("QuestsAndroid")
        loadedBase = null
        _binding = null
        super.onDestroyView()
    }
}
