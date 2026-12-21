interface DateTime24InputProps {
  /** Format: YYYY-MM-DDTHH:mm (24-jam) */
  value: string;
  onChange: (nextValue: string) => void;
  compact?: boolean;
  required?: boolean;
}

const HOURS_24 = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, '0'));
const MINUTES_60 = Array.from({ length: 60 }, (_, i) => String(i).padStart(2, '0'));

function splitValue(raw: string): { date: string; hour: string; minute: string } {
  const [datePart = '', timePart = '07:00'] = (raw || '').split('T');
  const [hRaw = '07', mRaw = '00'] = timePart.split(':');
  const hNum = Math.min(23, Math.max(0, Number.parseInt(hRaw, 10) || 0));
  const mNum = Math.min(59, Math.max(0, Number.parseInt(mRaw, 10) || 0));
  return {
    date: datePart,
    hour: String(hNum).padStart(2, '0'),
    minute: String(mNum).padStart(2, '0'),
  };
}

/**
 * Input tanggal + jam 24-jam murni (00:00 – 23:59) tanpa AM/PM,
 * agar tidak membingungkan guru/proktor pada Windows/Chrome berbahasa Inggris.
 */
export function DateTime24Input({ value, onChange, compact, required }: DateTime24InputProps) {
  const { date, hour, minute } = splitValue(value);

  const emit = (nextDate: string, nextHour: string, nextMinute: string) => {
    if (!nextDate) {
      onChange('');
      return;
    }
    onChange(`${nextDate}T${nextHour}:${nextMinute}`);
  };

  const sizeCls = compact ? 'h-9 px-2 text-xs' : 'h-10 px-2.5 text-sm';

  return (
    <div className="flex flex-wrap items-center gap-1.5">
      <input
        type="date"
        value={date}
        required={required}
        onChange={(e) => emit(e.target.value, hour, minute)}
        className={`flex-1 min-w-[132px] rounded-xl border border-line-strong bg-[#fffefa] text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft ${sizeCls}`}
      />
      <div className="inline-flex items-center gap-1 shrink-0" aria-label="Waktu 24 jam">
        <select
          aria-label="Jam (00-23)"
          value={hour}
          onChange={(e) => emit(date, e.target.value, minute)}
          className={`rounded-xl border border-line-strong bg-[#fffefa] font-mono font-bold text-ink focus:outline-none focus:border-brand ${sizeCls}`}
        >
          {HOURS_24.map((h) => (
            <option key={h} value={h}>
              {h}
            </option>
          ))}
        </select>
        <span className="font-mono font-extrabold text-ink-2">:</span>
        <select
          aria-label="Menit (00-59)"
          value={minute}
          onChange={(e) => emit(date, hour, e.target.value)}
          className={`rounded-xl border border-line-strong bg-[#fffefa] font-mono font-bold text-ink focus:outline-none focus:border-brand ${sizeCls}`}
        >
          {MINUTES_60.map((m) => (
            <option key={m} value={m}>
              {m}
            </option>
          ))}
        </select>
      </div>
    </div>
  );
}
