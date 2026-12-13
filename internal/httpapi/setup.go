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
<title>Setup Awal — CAT Sekolah</title>
<style>body{font-family:system-ui,sans-serif;background:#f3f4f6;display:flex;justify-content:center;padding:32px}
.card{background:#fff;padding:24px;border-radius:12px;width:100%;max-width:400px;box-shadow:0 2px 10px rgba(0,0,0,.08)}
input,button{width:100%;box-sizing:border-box;padding:10px;margin:8px 0;border-radius:8px;font-size:.95rem}
input{border:1px solid #d1d5db}button{border:0;background:#2563eb;color:#fff;font-weight:600;cursor:pointer}
.err{color:#b91c1c;font-size:.88rem;min-height:1.2em}.ok{color:#15803d;font-size:.9rem}</style></head>
<body><div class="card"><h2 style="margin-top:0">Wizard Setup Awal CAT</h2>
<p style="font-size:.9rem;color:#4b5563">Buat akun administrator pertama. Halaman ini otomatis nonaktif setelah admin terbuat.</p>
<form id="f"><input id="nis" value="admin" placeholder="Username admin" required>
<input id="nama" value="Administrator" placeholder="Nama lengkap" required>
<input id="pw" type="password" minlength="8" placeholder="Password (minimal 8 karakter)" required>
<div id="msg" class="err"></div><button type="submit">Buat Akun Admin</button></form></div>
<script>document.getElementById('f').addEventListener('submit',async e=>{e.preventDefault();
const r=await fetch('/api/setup',{method:'POST',headers:{'Content-Type':'application/json','X-CAT-Client':'setup-wizard'},
body:JSON.stringify({nis:nis.value,nama:nama.value,password:pw.value})});
const d=await r.json().catch(()=>({}));
if(r.ok){msg.className='ok';msg.textContent='Akun admin berhasil dibuat. Mengalihkan ke /panel...';setTimeout(()=>location.href='/panel',1200);}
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
