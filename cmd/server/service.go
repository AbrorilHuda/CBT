package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kardianos/service"
	qrcode "github.com/skip2/go-qrcode"
)

const serviceName = "CATOfflineServer"

type serviceProgram struct {
	pc  parsedConfig
	app *serverApp
}

func (p *serviceProgram) Start(_ service.Service) error {
	app, err := startServerApp(p.pc, false)
	if err != nil {
		return err
	}
	p.app = app
	return nil
}

func (p *serviceProgram) Stop(_ service.Service) error {
	if p.app != nil {
		p.app.Shutdown()
	}
	return nil
}

func buildServiceConfig(pc parsedConfig, forwardArgs []string) *service.Config {
	exe, _ := os.Executable()
	workDir := filepath.Dir(exe)
	// Always pass `run` as first service argument so SCM launches the server cleanly.
	svcArgs := append([]string{"run"}, forwardArgs...)
	return &service.Config{
		Name:             serviceName,
		DisplayName:      "CAT Offline Sekolah Server",
		Description:      "Server ujian CAT offline (Go + SQLite) untuk LAN sekolah",
		WorkingDirectory: workDir,
		Arguments:        svcArgs,
		Option: service.KeyValue{
			"StartType": "automatic",
			"Restart":   "always",
		},
	}
}

func handleServiceCommand(cmd string, pc parsedConfig, forwardArgs []string) error {
	prg := &serviceProgram{pc: pc}
	svcCfg := buildServiceConfig(pc, forwardArgs)
	s, err := service.New(prg, svcCfg)
	if err != nil {
		return fmt.Errorf("init service: %w", err)
	}

	_, port, _ := net.SplitHostPort(pc.cfg.Addr)
	if port == "" {
		port = "8080"
	}

	switch cmd {
	case "run":
		return s.Run()
	case "install":
		if err := s.Install(); err != nil {
			return fmt.Errorf("install service: %w", err)
		}
		if runtime.GOOS == "windows" {
			// Configure automatic restart on crash (5s delay, reset counter after 1 day).
			_ = exec.Command("sc.exe", "failure", serviceName, "reset=", "86400", "actions=", "restart/5000/restart/5000/restart/5000").Run()
			_ = exec.Command("sc.exe", "failureflag", serviceName, "1").Run()
			// Add inbound Windows Firewall rule for the configured port.
			ruleName := fmt.Sprintf("CAT Offline Server TCP %s", port)
			_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+ruleName).Run()
			if out, fErr := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
				"name="+ruleName, "dir=in", "action=allow", "protocol=TCP", "localport="+port).CombinedOutput(); fErr != nil {
				fmt.Fprintf(os.Stderr, "peringatan: gagal menambah aturan firewall (jalankan sebagai Administrator): %v (%s)\n", fErr, strings.TrimSpace(string(out)))
			} else {
				fmt.Printf("Aturan firewall ditambahkan: %s (TCP %s)\n", ruleName, port)
			}
		}
		fmt.Printf("Service %s berhasil diinstal (auto-restart saat crash aktif). Jalankan 'cat-server.exe start' untuk memulai.\n", serviceName)
		return nil
	case "uninstall":
		_ = s.Stop()
		if err := s.Uninstall(); err != nil {
			return fmt.Errorf("uninstall service: %w", err)
		}
		if runtime.GOOS == "windows" {
			ruleName := fmt.Sprintf("CAT Offline Server TCP %s", port)
			_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+ruleName).Run()
		}
		fmt.Printf("Service %s berhasil dihapus.\n", serviceName)
		return nil
	case "start":
		if err := s.Start(); err != nil {
			return fmt.Errorf("start service: %w", err)
		}
		fmt.Printf("Service %s dijalankan.\n", serviceName)
		return nil
	case "stop":
		if err := s.Stop(); err != nil {
			return fmt.Errorf("stop service: %w", err)
		}
		fmt.Printf("Service %s dihentikan.\n", serviceName)
		return nil
	default:
		return fmt.Errorf("perintah tidak dikenal: %s (gunakan: install | uninstall | start | stop | run)", cmd)
	}
}

func printConsoleQR(url string) {
	q, err := qrcode.New(url, qrcode.Medium)
	if err != nil {
		return
	}
	fmt.Fprintf(os.Stderr, "\nQR untuk HP (%s):\n%s\n", url, q.ToSmallString(false))
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
