package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"cat-aida/internal/auth"
	"cat-aida/internal/store"
)

const setupWizardHTML = `<!doctype html>
<html lang="id">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<link rel="icon" type="image/png" href="/favicon.png">
<title>Setup Awal — CAT Ainul Huda</title>
<style>
:root{
  --bg:#F4F1EA;--sheet:#FCFBF8;--subtle:#ECE7DC;--border:#DBD3C3;--border-strong:#C4BAA6;
  --ink:#18212C;--ink-2:#475464;--ink-3:#6B7786;
  --accent:#0F5C6E;--accent-deep:#0A3D4B;--accent-hover:#0B4958;--accent-soft:#E3F1F4;
  --ok:#146C49;--ok-soft:#E4F4EC;--ok-border:#9ED4B8;
  --err:#B42318;--err-soft:#FEE4E2;--err-border:#F7B3AD;
  --ease:cubic-bezier(0.22,1,0.36,1);
}
*{box-sizing:border-box}
html,body{margin:0;min-height:100%;background:var(--bg);color:var(--ink);font-family:'Plus Jakarta Sans','Segoe UI',system-ui,-apple-system,sans-serif;line-height:1.5;-webkit-font-smoothing:antialiased}
body{
  display:flex;align-items:center;justify-content:center;padding:clamp(16px,3vw,32px);
  background-image:radial-gradient(circle at 12% 10%,rgba(15,92,110,.07),transparent 42%),radial-gradient(circle at 88% 92%,rgba(15,92,110,.06),transparent 40%);
}
.shell{
  width:100%;max-width:940px;display:grid;grid-template-columns:1fr;gap:0;
  border-radius:20px;overflow:hidden;border:1px solid var(--border);
  box-shadow:0 22px 50px rgba(24,33,44,.10),0 2px 8px rgba(24,33,44,.04);
  background:var(--sheet);animation:rise .36s var(--ease) both;
}
@keyframes rise{from{opacity:0;transform:translateY(10px)}to{opacity:1;transform:none}}
.aside{
  background:linear-gradient(155deg,#0B3B49 0%,#0F5C6E 62%,#136B7E 100%);
  color:#F6F4EF;padding:clamp(26px,4vw,42px);display:flex;flex-direction:column;justify-content:space-between;gap:26px;position:relative;overflow:hidden;
}
.aside::after{
  content:"";position:absolute;inset:0;pointer-events:none;opacity:.08;
  background-image:radial-gradient(#fff 1px,transparent 1px);background-size:22px 22px;
}
.aside>*{position:relative;z-index:1}
.crest{display:flex;align-items:center;gap:14px}
.crest-logo{
  width:56px;height:56px;border-radius:14px;background:rgba(252,251,248,.14);border:1px solid rgba(252,251,248,.22);
  display:flex;align-items:center;justify-content:center;padding:6px;flex-shrink:0;
}
.crest-logo img{width:100%;height:100%;object-fit:contain}
.crest-org{font-size:.73rem;font-weight:700;letter-spacing:.09em;text-transform:uppercase;color:#B8DFE7}
.crest-app{font-size:1.12rem;font-weight:700;letter-spacing:-.01em;margin-top:2px}
.hero-title{margin:18px 0 10px;font-size:clamp(1.45rem,2.6vw,1.95rem);line-height:1.2;letter-spacing:-.025em;font-weight:700}
.hero-desc{margin:0;font-size:.93rem;color:rgba(246,244,239,.84);max-width:36ch}
.steps{list-style:none;margin:22px 0 0;padding:0;display:flex;flex-direction:column;gap:14px}
.steps li{display:flex;align-items:flex-start;gap:12px;font-size:.89rem;color:rgba(246,244,239,.92)}
.step-num{
  width:26px;height:26px;border-radius:999px;background:rgba(252,251,248,.16);border:1px solid rgba(252,251,248,.28);
  display:inline-flex;align-items:center;justify-content:center;font-weight:700;font-size:.78rem;flex-shrink:0;margin-top:1px;
}
.step-sub{display:block;font-size:.79rem;color:rgba(184,223,231,.82);margin-top:1px}
.aside-foot{
  padding-top:16px;border-top:1px solid rgba(252,251,248,.16);font-size:.8rem;color:rgba(246,244,239,.78);
  display:flex;align-items:center;gap:8px;
}
.dot-live{width:8px;height:8px;border-radius:999px;background:#5CE1A8;box-shadow:0 0 0 3px rgba(92,225,168,.24);flex-shrink:0}
.form-pane{padding:clamp(26px,4vw,42px);display:flex;flex-direction:column;justify-content:center;gap:18px}
.pane-kicker{font-size:.74rem;font-weight:700;letter-spacing:.08em;text-transform:uppercase;color:var(--accent)}
.pane-title{margin:4px 0 6px;font-size:clamp(1.32rem,2.3vw,1.6rem);letter-spacing:-.02em}
.pane-sub{margin:0;font-size:.9rem;color:var(--ink-2)}
form{display:flex;flex-direction:column;gap:14px}
.field{display:flex;flex-direction:column;gap:5px}
label{font-size:.84rem;font-weight:600;color:var(--ink)}
.input-wrap{position:relative;display:flex;align-items:center}
input{
  width:100%;min-height:44px;padding:10px 13px;border-radius:10px;border:1.5px solid var(--border-strong);
  background:#FFFEFA;font:inherit;font-size:.95rem;color:var(--ink);transition:border-color .15s,box-shadow .15s;
}
input:focus{outline:none;border-color:var(--accent);box-shadow:0 0 0 3px var(--accent-soft)}
.input-pw{padding-right:68px}
.pw-toggle{
  position:absolute;right:8px;border:0;background:transparent;color:var(--accent);font:inherit;font-size:.82rem;font-weight:700;
  padding:6px 10px;border-radius:7px;cursor:pointer;
}
.pw-toggle:hover{background:var(--accent-soft)}
.pw-hints{display:flex;flex-wrap:wrap;gap:10px;font-size:.78rem;color:var(--ink-3);margin-top:2px}
.pw-hint{display:inline-flex;align-items:center;gap:5px}
.pw-hint.ok{color:var(--ok);font-weight:600}
.banner{display:none;padding:11px 13px;border-radius:10px;font-size:.88rem;line-height:1.45;font-weight:500}
.banner.err{display:block;background:var(--err-soft);border:1px solid var(--err-border);color:var(--err)}
.banner.ok{display:block;background:var(--ok-soft);border:1px solid var(--ok-border);color:var(--ok)}
.submit-btn{
  width:100%;min-height:48px;border:0;border-radius:10px;background:var(--accent);color:#FCFBF8;
  font:inherit;font-size:.96rem;font-weight:700;cursor:pointer;margin-top:4px;
  transition:background-color .15s,transform .1s;
}
.submit-btn:hover:not(:disabled){background:var(--accent-hover)}
.submit-btn:active:not(:disabled){transform:translateY(1px)}
.submit-btn:disabled{opacity:.6;cursor:not-allowed}
.pane-foot{
  display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:8px;
  padding-top:12px;border-top:1px solid var(--border);font-size:.8rem;color:var(--ink-3);
}
@media(min-width:780px){.shell{grid-template-columns:1.02fr 1fr}}
@media(prefers-reduced-motion:reduce){.shell{animation:none}}
</style>
</head>
<body>
<main class="shell">
  <aside class="aside">
    <div>
      <div class="crest">
        <div class="crest-logo"><img src="/logo.png" alt="Logo Pondok Pesantren Ainul Huda"></div>
        <div>
          <div class="crest-org">Pondok Pesantren Ainul Huda</div>
          <div class="crest-app">CAT Ainul Huda • Server Lokal</div>
        </div>
      </div>
      <h1 class="hero-title">Siapkan server ujian offline dalam satu menit.</h1>
      <p class="hero-desc">Database masih bersih. Buat akun administrator pertama untuk mulai mengelola ujian, santri, dan pengawasan ruang.</p>
      <ol class="steps">
        <li>
          <span class="step-num">1</span>
          <div><strong>Buat Akun Administrator</strong><span class="step-sub">Halaman setup ini otomatis terkunci begitu admin pertama tersimpan.</span></div>
        </li>
        <li>
          <span class="step-num">2</span>
          <div><strong>Impor Santri &amp; Cetak Kartu PIN</strong><span class="step-sub">Bagi sesi gelombang fleksibel dan cetak kartu berlogo Ainul Huda.</span></div>
        </li>
        <li>
          <span class="step-num">3</span>
          <div><strong>Buat Ujian &amp; Buka Pintu Token</strong><span class="step-sub">Pantau progres santri secara langsung dari Ruang Proktor.</span></div>
        </li>
      </ol>
    </div>
    <div class="aside-foot">
      <span class="dot-live" aria-hidden="true"></span>
      <span>Berjalan 100% offline di jaringan lokal sekolah</span>
    </div>
  </aside>

  <section class="form-pane" aria-labelledby="setup-heading">
    <div>
      <div class="pane-kicker">Instalasi Pertama</div>
      <h2 id="setup-heading" class="pane-title">Wizard Setup Awal CAT</h2>
      <p class="pane-sub">Gunakan password yang mudah Anda ingat namun aman (minimal 8 karakter).</p>
    </div>

    <div id="msg" class="banner" role="alert"></div>

    <form id="f">
      <div class="field">
        <label for="nis">Username Admin</label>
        <input id="nis" value="admin" autocomplete="username" placeholder="Contoh: admin" required>
      </div>
      <div class="field">
        <label for="nama">Nama Lengkap Pengelola</label>
        <input id="nama" value="Administrator Ainul Huda" placeholder="Nama lengkap" required>
      </div>
      <div class="field">
        <label for="pw">Password Admin</label>
        <div class="input-wrap">
          <input id="pw" class="input-pw" type="password" minlength="8" autocomplete="new-password" placeholder="Minimal 8 karakter" required>
          <button type="button" class="pw-toggle" id="tog1">Lihat</button>
        </div>
        <div class="pw-hints">
          <span id="h-len" class="pw-hint">○ Minimal 8 karakter</span>
          <span id="h-match" class="pw-hint">○ Konfirmasi cocok</span>
        </div>
      </div>
      <div class="field">
        <label for="pw2">Ulangi Password</label>
        <div class="input-wrap">
          <input id="pw2" class="input-pw" type="password" minlength="8" autocomplete="new-password" placeholder="Ketik ulang password yang sama" required>
          <button type="button" class="pw-toggle" id="tog2">Lihat</button>
        </div>
      </div>
      <button type="submit" id="btn" class="submit-btn">Buat Akun Admin &amp; Masuk Panel</button>
    </form>

    <div class="pane-foot">
      <span>Khusus perangkat server pengelola</span>
      <span>SQLite WAL • Tanpa Internet</span>
    </div>
  </section>
</main>
<script>
const nis=document.getElementById('nis'),nama=document.getElementById('nama'),pw=document.getElementById('pw'),pw2=document.getElementById('pw2');
const msg=document.getElementById('msg'),btn=document.getElementById('btn'),hLen=document.getElementById('h-len'),hMatch=document.getElementById('h-match');
function bindToggle(tBtn,inp){tBtn.addEventListener('click',()=>{const s=inp.type==='password';inp.type=s?'text':'password';tBtn.textContent=s?'Tutup':'Lihat';});}
bindToggle(document.getElementById('tog1'),pw);bindToggle(document.getElementById('tog2'),pw2);
function updateHints(){
  const okLen=pw.value.length>=8;
  const okMatch=pw.value.length>0&&pw.value===pw2.value;
  hLen.className='pw-hint'+(okLen?' ok':'');hLen.textContent=(okLen?'✓':'○')+' Minimal 8 karakter';
  hMatch.className='pw-hint'+(okMatch?' ok':'');hMatch.textContent=(okMatch?'✓':'○')+' Konfirmasi cocok';
}
pw.addEventListener('input',updateHints);pw2.addEventListener('input',updateHints);
document.getElementById('f').addEventListener('submit',async e=>{
  e.preventDefault();msg.className='banner';msg.textContent='';
  if(pw.value.length<8){msg.className='banner err';msg.textContent='Password minimal 8 karakter.';pw.focus();return;}
  if(pw.value!==pw2.value){msg.className='banner err';msg.textContent='Konfirmasi password tidak sama. Periksa kembali.';pw2.focus();return;}
  btn.disabled=true;btn.textContent='Menyimpan akun admin...';
  try{
    const r=await fetch('/api/setup',{method:'POST',headers:{'Content-Type':'application/json','X-CAT-Client':'setup-wizard'},
      body:JSON.stringify({nis:nis.value.trim(),nama:nama.value.trim(),password:pw.value})});
    const d=await r.json().catch(()=>({}));
    if(r.ok){
      msg.className='banner ok';msg.textContent='Akun admin berhasil dibuat! Mengalihkan ke Panel Admin...';
      setTimeout(()=>location.href='/panel',1000);
    }else{
      msg.className='banner err';msg.textContent=d.error||'Setup gagal. Periksa isian Anda.';
      btn.disabled=false;btn.textContent='Buat Akun Admin & Masuk Panel';
    }
  }catch{
    msg.className='banner err';msg.textContent='Tidak dapat terhubung ke server CAT.';
    btn.disabled=false;btn.textContent='Buat Akun Admin & Masuk Panel';
  }
});
</script>
</body>
</html>`

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	hasAdmin, err := s.store.HasAdmin(r.Context())
	if err != nil {
		s.logger.Error("check admin status failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup": !hasAdmin,
	})
}

func (s *Server) handleSetupPage(w http.ResponseWriter, r *http.Request) {
	hasAdmin, err := s.store.HasAdmin(r.Context())
	if err != nil {
		s.logger.Error("check admin failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if hasAdmin {
		writeErrorCode(w, http.StatusNotFound, "setup_completed", "setup awal sudah selesai (admin sudah ada)")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(setupWizardHTML))
}

type setupAdminReq struct {
	NIS      string `json:"nis"`
	Nama     string `json:"nama"`
	Password string `json:"password"`
}

func (s *Server) handleSetupCreateAdmin(w http.ResponseWriter, r *http.Request) {
	var req setupAdminReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	req.NIS = strings.TrimSpace(req.NIS)
	req.Nama = strings.TrimSpace(req.Nama)
	if req.NIS == "" || len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "username wajib diisi dan password minimal 8 karakter")
		return
	}
	if req.Nama == "" {
		req.Nama = "Administrator"
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if err := s.store.CreateInitialAdmin(r.Context(), req.NIS, req.Nama, hash); err != nil {
		if errors.Is(err, store.ErrSetupCompleted) {
			writeErrorCode(w, http.StatusConflict, "setup_completed", "admin sudah ada")
			return
		}
		s.logger.Error("create initial admin failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"created": true, "nis": req.NIS})
}
