package com.quests.hud

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.content.res.ColorStateList
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.view.LayoutInflater
import android.view.View
import android.view.ViewGroup
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.fragment.app.Fragment
import androidx.lifecycle.lifecycleScope
import com.google.zxing.integration.android.IntentIntegrator
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import com.quests.hud.data.PrefsStore
import com.quests.hud.databinding.FragmentSettingsBinding
import com.quests.hud.net.ApiClient
import com.quests.hud.net.ApiError
import com.quests.hud.service.QuestsService
import kotlinx.coroutines.launch

/** Welcome / settings page of the swipe hub — sits immediately to the left of the journal. */
class SettingsFragment : Fragment() {

    private var _binding: FragmentSettingsBinding? = null
    private val binding get() = _binding!!
    private lateinit var prefs: PrefsStore
    private var manualExpanded = false
    private var controlsExpanded = false

    private val requestNotificationPermission =
        registerForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            if (granted) startQuestsServiceNow()
        }

    private val qrLauncher =
        registerForActivityResult(ScanContract()) { result ->
            val raw = result.contents ?: return@registerForActivityResult
            val payload = PairPayload.parse(raw)
            if (payload == null) {
                showStatus(getString(R.string.status_qr_invalid))
                return@registerForActivityResult
            }
            applyPairPayload(payload)
        }

    override fun onCreateView(
        inflater: LayoutInflater,
        container: ViewGroup?,
        savedInstanceState: Bundle?,
    ): View {
        _binding = FragmentSettingsBinding.inflate(inflater, container, false)
        return binding.root
    }

    override fun onViewCreated(view: View, savedInstanceState: Bundle?) {
        super.onViewCreated(view, savedInstanceState)
        prefs = PrefsStore(requireContext())
        binding.apiBaseInput.setText(prefs.apiBase.orEmpty())
        binding.apiTokenInput.setText(prefs.apiToken.orEmpty())

        binding.saveButton.setOnClickListener { onSave() }
        binding.scanQrButton.setOnClickListener {
            val options = ScanOptions().apply {
                setDesiredBarcodeFormats(IntentIntegrator.QR_CODE)
                setPrompt(getString(R.string.qr_scan_prompt))
                setBeepEnabled(false)
                setOrientationLocked(true)
            }
            qrLauncher.launch(options)
        }
        binding.startServiceButton.setOnClickListener { startQuestsService() }
        binding.reloadSiteButton.setOnClickListener {
            HubNav.reloadRequested = true
            (activity as? HubActivity)?.goToJournal()
        }

        binding.manualToggle.setOnClickListener {
            manualExpanded = !manualExpanded
            renderToggles()
        }
        binding.controlsToggle.setOnClickListener {
            controlsExpanded = !controlsExpanded
            renderToggles()
        }
        renderToggles()

        // Apply system-bar insets so edge-to-edge on Android 15–17 doesn't overlap content.
        val baseTop = binding.settingsContent.paddingTop
        val baseBottom = binding.settingsContent.paddingBottom
        ViewCompat.setOnApplyWindowInsetsListener(binding.settingsContent) { v, insets ->
            val bars = insets.getInsets(WindowInsetsCompat.Type.systemBars())
            v.setPadding(v.paddingLeft, baseTop + bars.top, v.paddingRight, baseBottom + bars.bottom)
            insets
        }

        // ViewPager2's native dragging is off (see HubActivity) — settings is
        // the start of a linear strip (no wrap), so only left→journal exists.
        binding.root.onSwipeLeft = { (activity as? HubActivity)?.goToJournal() }
    }

    override fun onResume() {
        super.onResume()
        val pair = HubNav.pendingPair
        if (pair != null) {
            HubNav.pendingPair = null
            applyPairPayload(pair)
        }
        refreshIndicators()
    }

    private fun renderToggles() {
        binding.manualToggle.text = getString(R.string.section_manual_setup)
        binding.manualToggle.setCompoundDrawablesRelativeWithIntrinsicBounds(
            0,
            0,
            if (manualExpanded) R.drawable.ic_chevron_down else R.drawable.ic_chevron_right,
            0,
        )
        binding.manualSection.visibility = if (manualExpanded) View.VISIBLE else View.GONE

        binding.controlsToggle.text = getString(R.string.section_controls)
        binding.controlsToggle.setCompoundDrawablesRelativeWithIntrinsicBounds(
            0,
            0,
            if (controlsExpanded) R.drawable.ic_chevron_down else R.drawable.ic_chevron_right,
            0,
        )
        binding.controlsSection.visibility = if (controlsExpanded) View.VISIBLE else View.GONE
    }

    private fun showStatus(text: String) {
        binding.statusText.text = text
        binding.statusText.visibility = if (text.isBlank()) View.GONE else View.VISIBLE
    }

    private fun setDot(dot: View, colorRes: Int) {
        val color = ContextCompat.getColor(requireContext(), colorRes)
        ViewCompat.setBackgroundTintList(dot, ColorStateList.valueOf(color))
    }

    private fun refreshIndicators() {
        if (_binding == null) return
        val running = QuestsService.isRunning
        setDot(binding.serviceStatusDot, if (running) R.color.quests_ok else R.color.quests_fg_muted)
        binding.serviceStatusText.text = getString(
            R.string.status_service_label,
        ) + ": " + getString(
            if (running) R.string.status_service_running else R.string.status_service_stopped,
        )

        val base = prefs.apiBase?.trim()?.trimEnd('/')
        if (base.isNullOrBlank()) {
            setDot(binding.siteStatusDot, R.color.quests_fg_muted)
            binding.siteStatusText.text = getString(R.string.status_site_label) + ": " + getString(R.string.status_site_unknown)
            return
        }

        setDot(binding.siteStatusDot, R.color.quests_accent)
        binding.siteStatusText.text = getString(R.string.status_site_label) + ": " + getString(R.string.status_site_checking)

        val token = prefs.apiToken?.ifBlank { null }
        viewLifecycleOwner.lifecycleScope.launch {
            try {
                val client = ApiClient(base, token)
                client.authState()
                if (_binding == null) return@launch
                setDot(binding.siteStatusDot, R.color.quests_ok)
                binding.siteStatusText.text = getString(R.string.status_site_label) + ": " + getString(R.string.status_site_ok)
            } catch (_: Exception) {
                if (_binding == null) return@launch
                setDot(binding.siteStatusDot, R.color.quests_danger)
                binding.siteStatusText.text = getString(R.string.status_site_label) + ": " + getString(R.string.status_site_error)
            }
        }
    }

    private fun applyPairPayload(payload: PairPayload) {
        binding.apiBaseInput.setText(payload.url)
        // Save the server URL so the user can open WebView and sign in directly;
        // once authenticated, WebHubFragment auto-mints/rotates this device's token.
        prefs.apiBase = payload.url
        HubNav.reloadRequested = true
        val details = buildList {
            payload.username?.let { add(getString(R.string.qr_detail_user, it)) }
            payload.workspace?.let { add(getString(R.string.qr_detail_ws, it)) }
        }.joinToString(", ")
        showStatus(
            if (details.isNotEmpty()) {
                getString(R.string.status_qr_paired_details, payload.url, details)
            } else {
                getString(R.string.status_qr_paired, payload.url)
            },
        )
        controlsExpanded = true
        renderToggles()
        refreshIndicators()
    }

    override fun onDestroyView() {
        _binding = null
        super.onDestroyView()
    }

    private fun onSave() {
        val base = binding.apiBaseInput.text.toString().trim()
        val token = binding.apiTokenInput.text.toString().trim()

        if (base.isEmpty()) {
            showStatus(getString(R.string.status_error_empty_url))
            return
        }

        showStatus(getString(R.string.status_checking))

        viewLifecycleOwner.lifecycleScope.launch {
            try {
                val client = ApiClient(base.trimEnd('/'), token.ifBlank { null })
                val authState = client.authState()
                val authRequired = authState.optBoolean("auth_required", false)

                if (authRequired && token.isBlank()) {
                    showStatus(getString(R.string.status_error_token_required))
                    return@launch
                }

                // health requires auth when auth_required is true; also doubles
                // as a token validity check.
                client.health()

                prefs.apiBase = base.trimEnd('/')
                prefs.apiToken = token.ifBlank { null }
                // Same address or not, reload the site with what was just saved.
                HubNav.reloadRequested = true
                showStatus(getString(R.string.status_ok))
                refreshIndicators()
                (activity as? HubActivity)?.goToJournal()
            } catch (e: ApiError) {
                showStatus(getString(R.string.status_error_api, e.message))
            } catch (e: Exception) {
                showStatus(getString(R.string.status_error_generic, e.message))
            }
        }
    }

    private fun startQuestsService() {
        val context = requireContext()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
            PackageManager.PERMISSION_GRANTED
        ) {
            requestNotificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
            return
        }
        startQuestsServiceNow()
    }

    private fun startQuestsServiceNow() {
        val context = requireContext()
        val intent = Intent(context, QuestsService::class.java)
        ContextCompat.startForegroundService(context, intent)
        binding.root.postDelayed({ refreshIndicators() }, 300)
        requestBatteryOptimizationExemption()
    }

    // Without this, custom-firmware task killers (and stock Doze on some
    // OEMs) can still kill the foreground service between polls even though
    // it's marked ongoing — see quest=192 step 719.
    private fun requestBatteryOptimizationExemption() {
        val context = requireContext()
        val powerManager = context.getSystemService(PowerManager::class.java)
        if (powerManager.isIgnoringBatteryOptimizations(context.packageName)) return
        val intent = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS).apply {
            data = Uri.parse("package:${context.packageName}")
        }
        startActivity(intent)
    }
}
