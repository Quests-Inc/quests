package com.quests.hud

import android.net.Uri
import org.json.JSONObject

/**
 * Safe pairing payload parsed from `quests://pair?url=...&user=...&ws=...`
 * (or equivalent JSON). Never carries a token or session secret.
 */
data class PairPayload(
    val url: String,
    val username: String? = null,
    val workspace: String? = null,
) {
    companion object {
        fun parse(raw: String): PairPayload? {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) return null

            if (trimmed.startsWith("{")) {
                return runCatching {
                    val obj = JSONObject(trimmed)
                    val url = normalizeUrl(obj.optString("url")) ?: return null
                    PairPayload(
                        url = url,
                        username = obj.optString("user").ifBlank { obj.optString("username") }.ifBlank { null },
                        workspace = obj.optString("ws").ifBlank { obj.optString("workspace") }.ifBlank { null },
                    )
                }.getOrNull()
            }

            if (trimmed.startsWith("quests://pair", ignoreCase = true)) {
                val uri = Uri.parse(trimmed)
                val url = normalizeUrl(uri.getQueryParameter("url")) ?: return null
                return PairPayload(
                    url = url,
                    username = uri.getQueryParameter("user")?.takeIf { it.isNotBlank() },
                    workspace = uri.getQueryParameter("ws")?.takeIf { it.isNotBlank() },
                )
            }

            // Allow scanning a bare https:// URL directly as a convenience.
            val direct = normalizeUrl(trimmed)
            return direct?.let { PairPayload(url = it) }
        }

        private fun normalizeUrl(raw: String?): String? {
            val value = raw?.trim()?.trimEnd('/') ?: return null
            val uri = Uri.parse(value)
            val scheme = uri.scheme?.lowercase()
            if (scheme != "http" && scheme != "https") return null
            if (uri.host.isNullOrBlank()) return null
            return value
        }
    }
}
