package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"cat-aida/internal/auth"
	"cat-aida/internal/store"
)

const setupWizardHTML = `<!doctype html>
<html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<link rel="icon" type="image/png" href="/favicon.png">
<title>Setup Awal — CAT Ainul Huda</title>
<style>body{font-family:system-ui,-apple-system,sans-serif;background:#F6F4EF;color:#1B2430;display:flex;justify-content:center;align-items:center;min-height:100vh;margin:0;padding:24px;box-sizing:border-box}
.card{background:#FCFBF8;border:1px solid #DDD6C7;padding:28px;border-radius:16px;width:100%;max-width:430px;box-shadow:0 4px 18px rgba(27,36,48,.06)}
.brand{display:flex;align-items:center;gap:12px;margin-bottom:14px}.brand img{width:52px;height:52px;object-fit:contain}
.kicker{font-size:.75rem;font-weight:700;letter-spacing:.06em;text-transform:uppercase;color:#0F5C6E}
h2{margin:2px 0 0;font-size:1.3rem}label{display:block;font-size:.85rem;font-weight:600;margin:10px 0 4px}
input,button{width:100%;box-sizing:border-box;padding:11px 12px;border-radius:8px;font-size:.96rem}
input{border:1.5px solid #C6BDA9;background:#FFFEFA}input:focus{outline:none;border-color:#0F5C6E}
button{border:0;background:#0F5C6E;color:#FCFBF8;font-weight:600;cursor:pointer;margin-top:14px}button:hover{background:#0A4654}
.err{color:#B91C1C;font-size:.88rem;min-height:1.2em;margin-top:8px}.ok{color:#156E4B;font-size:.9rem;margin-top:8px;font-weight:600}</style></head>
<body><div class="card"><div class="brand"><img src="/logo.png" alt="Logo Ainul Huda"><div><div class="kicker">Pondok Pesantren Ainul Huda</div><h2>Wizard Setup Awal CAT</h2></div></div>
<p style="font-size:.9rem;color:#495463;line-height:1.5;margin:0 0 14px">Buat akun administrator pertama untuk mengelola ujian, santri, dan bank soal. Halaman ini otomatis terkunci setelah admin dibuat.</p>
<form id="f"><label for="nis">Username Admin</label><input id="nis" value="admin" placeholder="Contoh: admin" required>
<label for="nama">Nama Lengkap</label><input id="nama" value="Administrator Ainul Huda" placeholder="Nama lengkap" required>
<label for="pw">Password (minimal 8 karakter)</label><input id="pw" type="password" minlength="8" placeholder="Minimal 8 karakter" required>
<div id="msg" class="err"></div><button type="submit">Buat Akun Admin &amp; Masuk Panel</button></form></div>
<script>document.getElementById('f').addEventListener('submit',async e=>{e.preventDefault();
const r=await fetch('/api/setup',{method:'POST',headers:{'Content-Type':'application/json','X-CAT-Client':'setup-wizard'},
body:JSON.stringify({nis:nis.value,nama:nama.value,password:pw.value})});
const d=await r.json().catch(()=>({}));
if(r.ok){msg.className='ok';msg.textContent='Akun admin berhasil dibuat. Mengalihkan ke Panel Admin...';setTimeout(()=>location.href='/panel',1100);}
else{msg.className='err';msg.textContent=d.error||'Setup gagal';}});</script></body></html>`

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
