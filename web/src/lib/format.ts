import { ApiError } from './api';

export function formatCountdown(totalSeconds: number): string {
  const safe = Math.max(0, Math.floor(totalSeconds));
  const hrs = Math.floor(safe / 3600);
  const mins = Math.floor((safe % 3600) / 60);
  const secs = safe % 60;
  const pad = (n: number) => String(n).padStart(2, '0');
  if (hrs > 0) {
    return `${pad(hrs)}:${pad(mins)}:${pad(secs)}`;
  }
  return `${pad(mins)}:${pad(secs)}`;
}

export function formatDurationLabel(durasiDetik: number): string {
  const mins = Math.round(durasiDetik / 60);
  if (mins >= 60 && mins % 60 === 0) {
    const h = mins / 60;
    return `${mins} menit (${h} jam)`;
  }
  return `${mins} menit`;
}

export function formatBytes(bytes: number): string {
  if (bytes <= 0) return '0 KB';
  if (bytes < 1024 * 1024) {
    return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  }
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function formatExamWindow(mulaiUnix: number, selesaiUnix: number): string {
  try {
    const pad = (n: number) => String(n).padStart(2, '0');
    const fmtDate = new Intl.DateTimeFormat('id-ID', {
      day: '2-digit',
      month: 'short',
    });
    const d1 = new Date(mulaiUnix * 1000);
    const d2 = new Date(selesaiUnix * 1000);
    const t1 = `${pad(d1.getHours())}:${pad(d1.getMinutes())}`;
    const t2 = `${pad(d2.getHours())}:${pad(d2.getMinutes())}`;
    return `${fmtDate.format(d1)} ${t1} – ${fmtDate.format(d2)} ${t2}`;
  } catch {
    return '-';
  }
}

export function friendlyErrorMessage(err: unknown): string {
  if (!(err instanceof ApiError)) {
    return err instanceof Error ? err.message : 'Terjadi kesalahan yang tidak terduga.';
  }
  switch (err.code) {
    case 'invalid_credentials':
      return 'NIS atau PIN Kartu Ujian tidak cocok. Periksa kembali kartu ujian Anda.';
    case 'invalid_token':
      return 'Token ujian tidak ditemukan atau salah. Periksa kembali token dari pengawas ruang.';
    case 'needs_release':
      return 'Akun Anda masih aktif di perangkat lain. Minta pengawas melakukan "Release Sesi" agar Anda bisa masuk di perangkat ini.';
    case 'rate_limited':
      return `Terlalu banyak percobaan login gagal. Silakan tunggu ${err.retryAfterSeconds ?? 60} detik sebelum mencoba lagi.`;
    case 'exam_not_open':
      return 'Ujian belum dibuka atau waktu jendela ujian sudah berakhir. Hubungi pengawas ruang.';
    case 'token_closed':
      return 'Pintu token ujian masih ditutup oleh pengawas. Tunggu pengawas membuka pintu token.';
    case 'token_expired':
      return 'Masa berlaku token ujian telah habis. Minta pengawas ruang merilis atau mengacak token baru.';
    case 'shift_not_open':
      return err.message || 'Belum memasuki jadwal sesi ujian Anda. Hubungi pengawas ruang.';
    case 'session_not_ready':
      return 'Paket soal belum dikonfirmasi siap. Silakan tekan tombol Mulai Ujian kembali.';
    case 'session_closed':
      return 'Sesi ujian sudah selesai atau batas waktu telah habis.';
    case 'answer_too_long':
      return 'Jawaban esai melebihi batas maksimum karakter yang diperbolehkan.';
    case 'session_replaced':
      return 'Sesi Anda digantikan oleh login baru. Tenang, jawaban lokal Anda tetap aman — login ulang untuk melanjutkan.';
    case 'session_released':
      return 'Sesi Anda telah dilepas oleh pengawas. Login ulang untuk melanjutkan pengerjaan.';
    case 'network_error':
      return 'Tidak dapat terhubung ke server sekolah. Pastikan Anda terhubung ke WiFi ujian lalu coba lagi.';
    default:
      return err.message || 'Terjadi gangguan komunikasi dengan server.';
  }
}
