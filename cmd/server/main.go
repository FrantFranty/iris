// main.go starts the local Iris metasearch server (§40, §46): binds to
// 127.0.0.1 by default (HOST=0.0.0.0 for LAN access), serves the
// embedded web UI and the JSON API, and opens the browser
// automatically so the app truly runs as one double-clickable exe.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"

	"github.com/FrantFranty/iris/internal/api"
	"github.com/FrantFranty/iris/internal/cache"
	"github.com/FrantFranty/iris/internal/config"
	"github.com/FrantFranty/iris/internal/httpx"
	"github.com/FrantFranty/iris/internal/web"
)

func main() {
	cfg := config.Load()
	httpx.MaxRedirects = cfg.MaxRedirects

	// CLI flags override .env / environment values (which are already
	// applied inside config.Load).
	host := flag.String("host", "", "bind address (default 127.0.0.1, use 0.0.0.0 for LAN access)")
	port := flag.String("port", "", "port to listen on (default 8080)")
	noOpen := flag.Bool("no-open", false, "do not open the browser automatically (also NO_OPEN=1)")
	flag.Parse()

	if *host != "" {
		cfg.Host = *host
	}
	if *port != "" {
		cfg.Port = *port
	}

	c, err := cache.New(cfg.CacheDir)
	if err != nil {
		log.Printf("cache disabled: %v", err)
	}

	srv := api.New(cfg, c)

	mux := http.NewServeMux()
	mux.Handle("/", web.Handler())
	mux.Handle("/api/", srv.Routes())

	addr := cfg.Addr()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("cannot listen on %s: %v", addr, err)
		os.Exit(1)
	}

	// Browser opens on loopback when listening on all interfaces,
	// otherwise on the actual bound address.
	browserHost := cfg.Host
	if cfg.Host == "0.0.0.0" || cfg.Host == "::" || cfg.Host == "" {
		browserHost = "127.0.0.1"
	}
	url := fmt.Sprintf("http://%s", net.JoinHostPort(browserHost, cfg.Port))
	log.Printf("Iris listening on http://%s", addr)
	if cfg.Host == "0.0.0.0" || cfg.Host == "::" {
		if ip := localIP(); ip != "" {
			log.Printf("local network access: http://%s:%s", ip, cfg.Port)
		}
	}

	// Open the browser so a double-click on the exe is enough (§53).
	if !*noOpen && os.Getenv("NO_OPEN") == "" {
		go openBrowser(url)
	}

	if err := http.Serve(ln, mux); err != nil {
		log.Printf("server error: %v", err)
		os.Exit(1)
	}
}

// openBrowser opens url in the default browser on every supported OS.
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
	if err := cmd.Start(); err != nil {
		log.Printf("could not open browser automatically: %v", err)
	}
}

// localIP returns the primary LAN address of this machine (best-effort,
// used only for a log hint when HOST=0.0.0.0).
func localIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
		return addr.IP.String()
	}
	return ""
}
