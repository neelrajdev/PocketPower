package com.pocketpower.app

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent

/**
 * Shows the "ping me when done" notification while the app is open. It uses
 * only the platform NotificationManager, so no library is needed.
 */
class PocketPowerNotifier(private val context: Context) {

    private val manager = context.getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager

    private fun ensureChannel(): String? {
        val m = manager ?: return null
        val id = CHANNEL_ID
        val channel = NotificationChannel(id, "Ping from laptop", NotificationManager.IMPORTANCE_HIGH)
        channel.description = "Shows when a script on the laptop calls the ping endpoint."
        channel.enableVibration(true)
        m.createNotificationChannel(channel)
        return id
    }

    fun canNotify(): Boolean {
        val m = manager ?: return false
        val enabled = m.areNotificationsEnabled()
        val channel = m.getNotificationChannel(CHANNEL_ID)
        return enabled && (channel == null || channel.importance != NotificationManager.IMPORTANCE_NONE)
    }

    fun notifyPing(id: Int, title: String, text: String) {
        val m = manager ?: return
        val channelId = ensureChannel() ?: return
        if (!canNotify()) return
        val intent = Intent(context, MainActivity::class.java)
        intent.flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        val pending = PendingIntent.getActivity(context, 0, intent, flags)
        val notification = Notification.Builder(context, channelId)
            .setSmallIcon(android.R.drawable.ic_dialog_info)
            .setContentTitle(title)
            .setContentText(text)
            .setStyle(Notification.BigTextStyle().bigText(text))
            .setAutoCancel(true)
            .setContentIntent(pending)
            .setCategory(Notification.CATEGORY_ALARM)
            .build()
        try {
            m.notify(NOTIFICATION_ID, notification)
        } catch (e: SecurityException) {
            // Notification permission was not granted. The app banner still shows it.
        }
    }

    companion object {
        const val CHANNEL_ID = "pp_ping"
        const val NOTIFICATION_ID = 47824
    }
}
