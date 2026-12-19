package com.quests.hud

import android.content.Intent
import android.os.Bundle
import androidx.activity.OnBackPressedCallback
import androidx.appcompat.app.AppCompatActivity
import androidx.viewpager2.widget.ViewPager2
import com.quests.hud.data.PrefsStore
import com.quests.hud.databinding.ActivityHubBinding

/**
 * Swipeable hub: settings page + the SPA (quest=192). Replaces the old
 * separate MainActivity/QuestsWebActivity.
 */
class HubActivity : AppCompatActivity() {

    private lateinit var binding: ActivityHubBinding

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        binding = ActivityHubBinding.inflate(layoutInflater)
        setContentView(binding.root)

        binding.hubPager.orientation = ViewPager2.ORIENTATION_HORIZONTAL
        binding.hubPager.offscreenPageLimit = 1
        binding.hubPager.adapter = HubPagerAdapter(this)
        // The SPA owns its gestures and requests settings through its JS bridge.
        // Settings uses SwipeCaptureLayout for the return gesture.
        binding.hubPager.isUserInputEnabled = false

        val hasPair = handleDeepLink(intent)

        val startOnJournal = !hasPair && PrefsStore(this).isConfigured()
        if (startOnJournal && HubNav.pendingTab == null) {
            HubNav.pendingTab = HubNav.TAB_JOURNAL
        }
        binding.hubPager.setCurrentItem(
            if (startOnJournal) HubPagerAdapter.PAGE_SPA else HubPagerAdapter.PAGE_SETTINGS,
            false,
        )

        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (binding.hubPager.currentItem == HubPagerAdapter.PAGE_SETTINGS && PrefsStore(this@HubActivity).isConfigured()) {
                    goToJournal()
                    return
                }
                val spaFragment = supportFragmentManager.fragments
                    .filterIsInstance<WebHubFragment>()
                    .firstOrNull()
                if (spaFragment?.handleBack() == true) {
                    return
                }
                isEnabled = false
                onBackPressedDispatcher.onBackPressed()
                isEnabled = true
            }
        })
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        val hasPair = handleDeepLink(intent)
        if (hasPair) {
            goToSettings()
        } else if (HubNav.pendingQuestId != null && PrefsStore(this).isConfigured()) {
            goToJournal()
        }
    }

    private fun handleDeepLink(intent: Intent?): Boolean {
        val data = intent?.data
        if (data != null && data.scheme.equals("quests", ignoreCase = true) && data.host.equals("pair", ignoreCase = true)) {
            val payload = PairPayload.parse(data.toString())
            if (payload != null) {
                HubNav.pendingPair = payload
                intent.data = null
                return true
            }
        }
        val questId = intent?.getIntExtra(HubNav.EXTRA_QUEST_ID, 0) ?: 0
        if (questId > 0) {
            HubNav.pendingQuestId = questId
            HubNav.pendingTab = HubNav.TAB_JOURNAL
            intent?.removeExtra(HubNav.EXTRA_QUEST_ID)
        }
        return false
    }

    /** Settings → SPA, landing on "journal" (the common/forward case). */
    fun goToJournal() {
        if (HubNav.pendingTab == null) HubNav.pendingTab = HubNav.TAB_JOURNAL
        binding.hubPager.setCurrentItem(HubPagerAdapter.PAGE_SPA, true)
    }

    /** Journal → settings (swiping right off the first SPA tab). */
    fun goToSettings() {
        binding.hubPager.setCurrentItem(HubPagerAdapter.PAGE_SETTINGS, true)
    }
}
