import { useEffect, useRef, useState, type ChangeEvent, type ClipboardEvent } from 'react';
import { MathContent } from '../components/MathContent';
import { panelApi } from './panelApi';

interface RichTextEditorProps {
  value: string;
  onChange: (html: string) => void;
  placeholder?: string;
  minHeight?: number;
  allowImages?: boolean;
  allowMath?: boolean;
  allowTable?: boolean;
}

const MATH_PRESETS: { label: string; sample: string; tex: string }[] = [
  { label: 'Pecahan', sample: 'a/b', tex: '\\frac{a}{b}' },
  { label: 'Pangkat', sample: 'x²', tex: 'x^{2}' },
  { label: 'Akar', sample: '√x', tex: '\\sqrt{x}' },
  { label: 'Akar Pangkat 3', sample: '∛x', tex: '\\sqrt[3]{x}' },
  { label: 'Kali', sample: '×', tex: '\\times' },
  { label: 'Bagi', sample: '÷', tex: '\\div' },
  { label: 'Kurang/Lebih', sample: '±', tex: '\\pm' },
  { label: 'Lebih Kecil Sama', sample: '≤', tex: '\\le' },
  { label: 'Lebih Besar Sama', sample: '≥', tex: '\\ge' },
  { label: 'Tidak Sama', sample: '≠', tex: '\\ne' },
  { label: 'Pi', sample: 'π', tex: '\\pi' },
  { label: 'Derajat', sample: '°', tex: '^{\\circ}' },
  { label: 'Sudut', sample: '∠', tex: '\\angle ABC' },
  { label: 'Panah Reaksi', sample: '→', tex: '\\rightarrow' },
  { label: 'Sigma', sample: '∑', tex: '\\sum_{i=1}^{n} x_i' },
  { label: 'Integral', sample: '∫', tex: '\\int_{a}^{b} x\\,dx' },
];

/**
 * Strips Microsoft Word / arbitrary paste styles down to clean safe HTML matching server allowlist.
 */
function cleanPastedHTML(rawHtml: string): string {
  const doc = new DOMParser().parseFromString(rawHtml, 'text/html');
  const allowed = new Set([
    'P', 'BR', 'STRONG', 'B', 'EM', 'I', 'U', 'SUB', 'SUP',
    'UL', 'OL', 'LI', 'TABLE', 'THEAD', 'TBODY', 'TR', 'TH', 'TD', 'IMG',
  ]);

  const walk = (node: Node): string => {
    if (node.nodeType === Node.TEXT_NODE) {
      return (node.textContent || '')
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;');
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return '';
    const el = node as HTMLElement;
    let tag = el.tagName.toUpperCase();
    if (tag === 'B') tag = 'STRONG';
    if (tag === 'I') tag = 'EM';
    if (tag === 'DIV') tag = 'P';

    const inner = Array.from(el.childNodes).map(walk).join('');
    if (tag === 'BR') return '<br>';
    if (tag === 'IMG') {
      const src = el.getAttribute('src') || '';
      if (src.startsWith('/media/')) {
        const alt = (el.getAttribute('alt') || 'Gambar').replace(/"/g, '');
        return `<img src="${src}" alt="${alt}">`;
      }
      return '';
    }
    if (!allowed.has(tag)) return inner;
    const lower = tag.toLowerCase();
    return `<${lower}>${inner}</${lower}>`;
  };

  return Array.from(doc.body.childNodes).map(walk).join('');
}

function normalizeEditorHTML(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed || trimmed === '<br>' || trimmed === '<p><br></p>') return '';
  return trimmed
    .replace(/<b>/gi, '<strong>')
    .replace(/<\/b>/gi, '</strong>')
    .replace(/<i>/gi, '<em>')
    .replace(/<\/i>/gi, '</em>')
    .replace(/<div>/gi, '<p>')
    .replace(/<\/div>/gi, '</p>');
}

export function RichTextEditor({
  value,
  onChange,
  placeholder = 'Ketik teks di sini...',
  minHeight = 120,
  allowImages = true,
  allowMath = true,
  allowTable = true,
}: RichTextEditorProps) {
  const editorRef = useRef<HTMLDivElement | null>(null);
  const lastEmittedRef = useRef<string>(value);
  const savedRangeRef = useRef<Range | null>(null);

  const [uploading, setUploading] = useState(false);
  const [uploadErr, setUploadErr] = useState('');
  const [showMathHelper, setShowMathHelper] = useState(false);
  const [mathInput, setMathInput] = useState('\\frac{1}{2}');
  const [mathDisplay, setMathDisplay] = useState(false);
  const [showTablePicker, setShowTablePicker] = useState(false);
  const [tableRows, setTableRows] = useState(2);
  const [tableCols, setTableCols] = useState(3);
  const [showAdvancedHTML, setShowAdvancedHTML] = useState(false);

  // Sync external value changes (e.g. switching which question is edited)
  useEffect(() => {
    const el = editorRef.current;
    if (!el || showAdvancedHTML) return;
    if (value !== lastEmittedRef.current) {
      el.innerHTML = value || '';
      lastEmittedRef.current = value;
    }
  }, [value, showAdvancedHTML]);

  // Populate editor when exiting advanced HTML mode
  useEffect(() => {
    const el = editorRef.current;
    if (el && !showAdvancedHTML) {
      el.innerHTML = value || '';
      lastEmittedRef.current = value;
    }
  }, [showAdvancedHTML]); // eslint-disable-line react-hooks/exhaustive-deps

  const saveSelection = () => {
    const sel = window.getSelection();
    if (sel && sel.rangeCount > 0 && editorRef.current?.contains(sel.anchorNode)) {
      savedRangeRef.current = sel.getRangeAt(0).cloneRange();
    }
  };

  const restoreSelection = () => {
    const el = editorRef.current;
    if (!el) return;
    el.focus();
    if (savedRangeRef.current) {
      const sel = window.getSelection();
      if (sel) {
        sel.removeAllRanges();
        sel.addRange(savedRangeRef.current);
      }
    }
  };

  const emitCurrent = () => {
    const el = editorRef.current;
    if (!el) return;
    const cleaned = normalizeEditorHTML(el.innerHTML);
    lastEmittedRef.current = cleaned;
    onChange(cleaned);
  };

  const execFormat = (cmd: string, arg?: string) => {
    restoreSelection();
    document.execCommand(cmd, false, arg);
    saveSelection();
    emitCurrent();
  };

  const insertHTMLAtCursor = (htmlSnippet: string) => {
    restoreSelection();
    document.execCommand('insertHTML', false, htmlSnippet);
    saveSelection();
    emitCurrent();
  };

  const handlePaste = (e: ClipboardEvent<HTMLDivElement>) => {
    e.preventDefault();
    const html = e.clipboardData.getData('text/html');
    const text = e.clipboardData.getData('text/plain');
    if (html) {
      insertHTMLAtCursor(cleanPastedHTML(html));
    } else if (text) {
      const escaped = text
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/\r?\n/g, '<br>');
      insertHTMLAtCursor(escaped);
    }
  };

  const handleImageUpload = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploading(true);
    setUploadErr('');
    try {
      const up = await panelApi.uploadMedia(file);
      insertHTMLAtCursor(`<p><img src="${up.url}" alt="Gambar soal"></p><p><br></p>`);
    } catch (err) {
      setUploadErr(err instanceof Error ? err.message : 'Gagal mengunggah gambar');
    } finally {
      setUploading(false);
    }
  };

  const handleInsertTable = () => {
    const cols = Math.min(6, Math.max(2, tableCols));
    const rows = Math.min(8, Math.max(1, tableRows));
    const headCells = Array.from({ length: cols }, (_, i) => `<th>Judul ${i + 1}</th>`).join('');
    const bodyRows = Array.from(
      { length: rows },
      () => `<tr>${Array.from({ length: cols }, () => '<td>Isi</td>').join('')}</tr>`,
    ).join('');
    insertHTMLAtCursor(
      `<table><thead><tr>${headCells}</tr></thead><tbody>${bodyRows}</tbody></table><p><br></p>`,
    );
    setShowTablePicker(false);
  };

  const handleInsertMath = () => {
    const clean = mathInput.trim();
    if (!clean) return;
    const wrapped = mathDisplay ? `<p>\\[${clean}\\]</p><p><br></p>` : ` \\(${clean}\\) `;
    insertHTMLAtCursor(wrapped);
    setShowMathHelper(false);
  };

  const hasTeX = value.includes('\\(') || value.includes('\\[');

  return (
    <div className="rte-wrap">
      {/* Friendly Word-like Toolbar */}
      <div className="rte-toolbar" role="toolbar" aria-label="Alat format teks">
        {!showAdvancedHTML && (
          <>
            <button
              type="button"
              className="rte-btn"
              title="Tebal (Bold)"
              onMouseDown={(e) => {
                e.preventDefault();
                execFormat('bold');
              }}
            >
              <strong>B</strong>
            </button>
            <button
              type="button"
              className="rte-btn"
              title="Miring (Italic)"
              onMouseDown={(e) => {
                e.preventDefault();
                execFormat('italic');
              }}
            >
              <em>I</em>
            </button>
            <button
              type="button"
              className="rte-btn"
              title="Garis Bawah"
              onMouseDown={(e) => {
                e.preventDefault();
                execFormat('underline');
              }}
            >
              <u>U</u>
            </button>
            <span className="rte-sep" />
            <button
              type="button"
              className="rte-btn"
              title="Teks Bawah / Subskrip (contoh: H₂O)"
              onMouseDown={(e) => {
                e.preventDefault();
                execFormat('subscript');
              }}
            >
              x<sub>2</sub>
            </button>
            <button
              type="button"
              className="rte-btn"
              title="Pangkat / Superskrip (contoh: m²)"
              onMouseDown={(e) => {
                e.preventDefault();
                execFormat('superscript');
              }}
            >
              x<sup>2</sup>
            </button>
            <span className="rte-sep" />
            <button
              type="button"
              className="rte-btn"
              title="Daftar Poin"
              onMouseDown={(e) => {
                e.preventDefault();
                execFormat('insertUnorderedList');
              }}
            >
              • Poin
            </button>
            <button
              type="button"
              className="rte-btn"
              title="Daftar Bernomor"
              onMouseDown={(e) => {
                e.preventDefault();
                execFormat('insertOrderedList');
              }}
            >
              1. Nomor
            </button>

            {allowTable && (
              <button
                type="button"
                className={`rte-btn ${showTablePicker ? 'is-active' : ''}`}
                title="Sisipkan Tabel"
                onClick={() => {
                  saveSelection();
                  setShowMathHelper(false);
                  setShowTablePicker((v) => !v);
                }}
              >
                Tabel
              </button>
            )}

            {allowImages && (
              <label className="rte-btn" title="Unggah & sisipkan gambar ke dalam teks" style={{ cursor: 'pointer' }}>
                {uploading ? 'Mengunggah...' : 'Gambar'}
                <input
                  type="file"
                  accept=".webp,.png,.jpg,.jpeg,.gif"
                  style={{ display: 'none' }}
                  onClick={() => saveSelection()}
                  onChange={(e) => void handleImageUpload(e)}
                />
              </label>
            )}

            {allowMath && (
              <button
                type="button"
                className={`rte-btn ${showMathHelper ? 'is-active' : ''}`}
                title="Sisipkan Rumus Matematika / Kimia"
                onClick={() => {
                  saveSelection();
                  setShowTablePicker(false);
                  setShowMathHelper((v) => !v);
                }}
              >
                ∑ Rumus
              </button>
            )}
          </>
        )}

        <button
          type="button"
          className="rte-btn rte-btn-muted"
          style={{ marginLeft: 'auto' }}
          onClick={() => {
            setShowMathHelper(false);
            setShowTablePicker(false);
            setShowAdvancedHTML((v) => !v);
          }}
        >
          {showAdvancedHTML ? 'Mode Visual' : 'HTML'}
        </button>
      </div>

      {/* Simple Table Picker Bar */}
      {showTablePicker && (
        <div className="rte-popover">
          <div className="toolbar-row" style={{ gap: 10 }}>
            <span style={{ fontSize: '0.84rem', fontWeight: 700 }}>Sisipkan Tabel:</span>
            <label style={{ fontSize: '0.84rem', display: 'inline-flex', alignItems: 'center', gap: 5 }}>
              Baris
              <input
                type="number"
                min={1}
                max={8}
                value={tableRows}
                onChange={(e) => setTableRows(Number(e.target.value))}
                className="input"
                style={{ width: 64, minHeight: 34, padding: '4px 8px' }}
              />
            </label>
            <label style={{ fontSize: '0.84rem', display: 'inline-flex', alignItems: 'center', gap: 5 }}>
              Kolom
              <input
                type="number"
                min={2}
                max={6}
                value={tableCols}
                onChange={(e) => setTableCols(Number(e.target.value))}
                className="input"
                style={{ width: 64, minHeight: 34, padding: '4px 8px' }}
              />
            </label>
            <button type="button" className="btn btn-primary btn-sm" onClick={handleInsertTable}>
              Sisipkan
            </button>
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => setShowTablePicker(false)}>
              Batal
            </button>
          </div>
        </div>
      )}

      {/* Visual Math Formula Builder (friendly for non-IT teachers) */}
      {showMathHelper && (
        <div className="rte-popover">
          <div style={{ fontSize: '0.84rem', fontWeight: 700, marginBottom: 6 }}>
            Pilih Simbol / Rumus Cepat (klik lalu ubah angkanya):
          </div>
          <div className="math-preset-grid">
            {MATH_PRESETS.map((p) => (
              <button
                key={p.label}
                type="button"
                className="math-preset-btn"
                title={p.label}
                onClick={() => setMathInput((cur) => (cur.trim() ? `${cur} ${p.tex}` : p.tex))}
              >
                <span className="math-preset-sym">{p.sample}</span>
                <span className="math-preset-lbl">{p.label}</span>
              </button>
            ))}
          </div>

          <div className="toolbar-row" style={{ marginTop: 10 }}>
            <input
              className="input"
              style={{ flex: 1, minHeight: 38, fontFamily: 'var(--font-mono)', fontSize: '0.88rem' }}
              value={mathInput}
              onChange={(e) => setMathInput(e.target.value)}
              placeholder="Contoh: \frac{1}{2} + x^2"
            />
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              onClick={() => setMathInput('')}
            >
              Bersihkan
            </button>
          </div>

          <div className="preview-box" style={{ marginTop: 8, padding: '8px 12px' }}>
            <span style={{ fontSize: '0.74rem', fontWeight: 700, color: 'var(--ink-muted)', display: 'block' }}>
              HASIL TAMPILAN RUMUS:
            </span>
            <MathContent html={mathDisplay ? `\\[${mathInput}\\]` : `\\(${mathInput}\\)`} />
          </div>

          <div className="toolbar-row" style={{ justifyContent: 'space-between', marginTop: 10 }}>
            <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: '0.84rem' }}>
              <input
                type="checkbox"
                checked={mathDisplay}
                onChange={(e) => setMathDisplay(e.target.checked)}
              />
              Tampilkan di baris tengah (rumus besar)
            </label>
            <div className="toolbar-row" style={{ gap: 6 }}>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => setShowMathHelper(false)}>
                Batal
              </button>
              <button type="button" className="btn btn-primary btn-sm" onClick={handleInsertMath}>
                Sisipkan ke Soal
              </button>
            </div>
          </div>
        </div>
      )}

      {uploadErr && <div className="alert alert-error" style={{ margin: 8 }}>{uploadErr}</div>}

      {/* Editable Surface */}
      {showAdvancedHTML ? (
        <textarea
          className="rte-raw"
          style={{ minHeight }}
          value={value}
          onChange={(e) => {
            lastEmittedRef.current = e.target.value;
            onChange(e.target.value);
          }}
          placeholder={placeholder}
        />
      ) : (
        <div
          ref={editorRef}
          className="rte-editable rich-content"
          style={{ minHeight }}
          contentEditable
          suppressContentEditableWarning
          data-placeholder={placeholder}
          onInput={emitCurrent}
          onBlur={() => {
            saveSelection();
            emitCurrent();
          }}
          onKeyUp={saveSelection}
          onMouseUp={saveSelection}
          onPaste={handlePaste}
        />
      )}

      {/* Automatic live math preview ONLY when the question contains TeX formulas */}
      {hasTeX && (
        <div className="rte-math-preview">
          <div style={{ fontSize: '0.72rem', fontWeight: 700, color: 'var(--accent)', marginBottom: 4 }}>
            PRATINJAU RUMUS DI LAYAR SANTRI:
          </div>
          <MathContent html={value} />
        </div>
      )}
    </div>
  );
}
