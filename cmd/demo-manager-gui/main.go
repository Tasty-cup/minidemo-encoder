package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hx-w/minidemo-encoder/internal/demomanager"
	"github.com/hx-w/minidemo-encoder/internal/demomanager/gui"
)

func projectRootForExecutable(exe string) string {
	dir := filepath.Dir(exe)
	if strings.EqualFold(filepath.Base(dir), "build") {
		parent := filepath.Dir(dir)
		if _, err := os.Stat(filepath.Join(parent, "go.mod")); err == nil {
			return parent
		}
	}
	return dir
}

func run() error {
	configFile := flag.String("config", "", "optional manager settings file path")
	noBrowser := flag.Bool("no-browser", false, "run local GUI service without opening the visual window")
	port := flag.Int("port", 0, "local port (0 = automatically select free port)")
	flag.Parse()
	if *port < 0 || *port > 65535 {
		return errors.New("invalid port")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	projectRoot := projectRootForExecutable(exe)
	// go run builds in a temporary directory; use the current source root
	// when a go.mod is present so developer runs have predictable output.
	if cwd, err := os.Getwd(); err == nil {
		if _, statErr := os.Stat(filepath.Join(cwd, "go.mod")); statErr == nil {
			projectRoot = cwd
		}
	}
	path := *configFile
	if path == "" {
		path, err = demomanager.DefaultConfigPath()
		if err != nil {
			return err
		}
	}
	cfg, err := demomanager.Load(path, projectRoot)
	if err != nil {
		return err
	}
	service, err := gui.NewService(cfg, path)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return fmt.Errorf("unable to bind local GUI port: %w", err)
	}
	defer listener.Close()
	service.SetExpectedHost(listener.Addr().String())
	address := "http://" + listener.Addr().String() + "/"
	server := &http.Server{
		Handler:           service.Handler(),
		ReadHeaderTimeout: 8 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	errorsChan := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			errorsChan <- nil
		} else {
			errorsChan <- err
		}
	}()
	fmt.Println("Demo Studio running at " + address)
	if !*noBrowser {
		if err := openDesktopWindow(address); err != nil {
			// The service stays accessible if the browser cannot launch.
			return fmt.Errorf("GUI service started but could not open its window: %w", err)
		}
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-errorsChan:
			return err
		case <-ticker.C:
			// Once the app window is closed, browser heartbeats stop.
			// Do not abandon in-flight scans or Demo conversions.
			if service.IdleFor() > 3*time.Minute && !service.Busy() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = server.Shutdown(ctx)
				cancel()
				return nil
			}
		}
	}
}

func main() {
	// GUI builds have no attached console, so keep actionable errors in
	// the user's local settings directory instead of losing them.
	if configDir, err := os.UserConfigDir(); err == nil {
		logDir := filepath.Join(configDir, "MiniDemoEncoder")
		if os.MkdirAll(logDir, 0700) == nil {
			logPath := filepath.Join(logDir, "gui.log")
			if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600); err == nil {
				defer f.Close()
				log.SetOutput(f)
			}
		}
	}
	if err := run(); err != nil {
		log.Printf("GUI launch failed: %v", err)
		showLaunchError("Demo Studio 启动失败", err.Error())
		os.Exit(1)
	}
}
