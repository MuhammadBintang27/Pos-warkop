package id.warkop.pos;

import android.content.Intent;
import android.media.AudioAttributes;
import android.media.AudioManager;
import android.media.MediaPlayer;
import android.util.Log;

import androidx.core.app.NotificationChannelCompat;
import androidx.core.app.NotificationManagerCompat;

import com.capacitorjs.plugins.pushnotifications.MessagingService;

import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;

/**
 * Pengganti MessagingService Capacitor. Android meredam suara notifikasi beruntun dari aplikasi yang sama, jadi
 * notifikasinya dipasang di channel tanpa suara dan chime pesanan diputar sendiri untuk setiap push.
 */
public class PesananService extends MessagingService {
    private static final String CHANNEL = "pesanan_v3";

    // handleIntent dipanggil untuk semua push, juga saat aplikasi tertutup; onMessageReceived hanya saat aplikasi terbuka
    @Override
    public void handleIntent(Intent intent) {
        boolean notifikasi = "1".equals(intent.getStringExtra("gcm.n.e")) || "1".equals(intent.getStringExtra("gcm.notification.e"));
        if (!notifikasi) {
            super.handleIntent(intent);
            return;
        }
        NotificationManagerCompat nm = NotificationManagerCompat.from(this);
        nm.createNotificationChannel(new NotificationChannelCompat.Builder(CHANNEL, NotificationManagerCompat.IMPORTANCE_HIGH)
                .setName("Pesanan masuk").setSound(null, null).setVibrationEnabled(true).build());
        intent.putExtra("gcm.n.android_channel_id", CHANNEL); // server tetap mengirim pesanan_v2 untuk APK lama
        super.handleIntent(intent);

        // saat aplikasi di layar, halaman Pesanan Masuk yang membunyikan
        NotificationChannelCompat ch = nm.getNotificationChannelCompat(CHANNEL);
        boolean dimatikan = !nm.areNotificationsEnabled() || (ch != null && ch.getImportance() == NotificationManagerCompat.IMPORTANCE_NONE);
        if (!MainActivity.tampil && !dimatikan) bunyikan();
    }

    // ditunggu sampai selesai: push diproses satu per satu, jadi dua pesanan bersamaan berbunyi dua kali
    private void bunyikan() {
        AudioAttributes atribut = new AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_NOTIFICATION) // ikut volume notifikasi, mode senyap, dan Jangan Ganggu
                .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build();
        MediaPlayer mp = MediaPlayer.create(this, R.raw.pesanan, atribut, AudioManager.AUDIO_SESSION_ID_GENERATE);
        if (mp == null) return;
        try {
            CountDownLatch selesai = new CountDownLatch(1);
            mp.setOnCompletionListener(m -> selesai.countDown());
            mp.start();
            selesai.await(5, TimeUnit.SECONDS);
        } catch (Exception e) {
            Log.w("PesananService", "suara pesanan gagal", e);
        } finally {
            mp.release();
        }
    }
}
