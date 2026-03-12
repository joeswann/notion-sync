package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
	"time"
)

const plistLabel = "com.nmd.sync"

var plistTmpl = template.Must(template.New("plist").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>{{ .Label }}</string>
	<key>ProgramArguments</key>
	<array>
		<string>{{ .Binary }}</string>
		<string>watch</string>
		<string>{{ .SyncRoot }}</string>
	</array>
	<key>WorkingDirectory</key>
	<string>{{ .SyncRoot }}</string>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardOutPath</key>
	<string>{{ .LogOut }}</string>
	<key>StandardErrorPath</key>
	<string>{{ .LogErr }}</string>
	<key>EnvironmentVariables</key>
	<dict>
		<key>PATH</key>
		<string>/usr/local/bin:/usr/bin:/bin</string>
	</dict>
</dict>
</plist>
`))

type plistData struct {
	Label    string
	Binary   string
	SyncRoot string
	LogOut   string
	LogErr   string
}

func plistPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", plistLabel+".plist")
}

func logDir() string {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "Library", "Logs", "nmd")
	os.MkdirAll(dir, 0755)
	return dir
}

func findBinary() string {
	// prefer the installed location
	if p, err := exec.LookPath("nmd"); err == nil {
		abs, _ := filepath.Abs(p)
		return abs
	}
	// fall back to binary in current dir
	exe, _ := os.Executable()
	abs, _ := filepath.Abs(exe)
	return abs
}

func cmdServiceInstall(args []string) {
	dir := resolveDir(args)
	syncRoot, _ := findSyncRoot(dir)
	bin := findBinary()
	logs := logDir()

	data := plistData{
		Label:    plistLabel,
		Binary:   bin,
		SyncRoot: syncRoot,
		LogOut:   filepath.Join(logs, "out.log"),
		LogErr:   filepath.Join(logs, "err.log"),
	}

	path := plistPath()
	os.MkdirAll(filepath.Dir(path), 0755)

	f, err := os.Create(path)
	if err != nil {
		log.Fatalf("creating plist: %v", err)
	}
	defer f.Close()

	if err := plistTmpl.Execute(f, data); err != nil {
		log.Fatalf("writing plist: %v", err)
	}

	fmt.Printf("installed %s\n", path)
	fmt.Printf("  binary:    %s\n", bin)
	fmt.Printf("  sync root: %s\n", syncRoot)
	fmt.Printf("  logs:      %s/\n", logs)
	fmt.Println("\nrun 'nmd service start' to start the daemon")
}

func cmdServiceUninstall() {
	path := plistPath()

	// stop first if loaded
	if isLoaded() {
		launchctl("bootout", guiDomain()+"/"+plistLabel)
	}

	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		log.Fatalf("removing plist: %v", err)
	}

	fmt.Println("uninstalled service")
}

func cmdServiceStart() {
	path := plistPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		log.Fatal("service not installed. run 'nmd service install' first")
	}

	if isLoaded() {
		fmt.Println("service is already running")
		return
	}

	launchctl("bootstrap", guiDomain(), path)
	fmt.Println("started nmd service")
}

func cmdServiceStop() {
	if !isLoaded() {
		fmt.Println("service is not running")
		return
	}

	launchctl("bootout", guiDomain()+"/"+plistLabel)
	fmt.Println("stopped nmd service")
}

func cmdServiceRestart() {
	path := plistPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		log.Fatal("service not installed. run 'nmd service install' first")
	}

	if isLoaded() {
		launchctl("bootout", guiDomain()+"/"+plistLabel)
		fmt.Println("stopped nmd service")
		// launchd needs time to fully release the service before re-bootstrap
		for i := 0; i < 30; i++ {
			time.Sleep(500 * time.Millisecond)
			if !isLoaded() {
				break
			}
		}
		// extra grace period for launchd internal cleanup
		time.Sleep(500 * time.Millisecond)
	}

	launchctl("bootstrap", guiDomain(), path)
	fmt.Println("started nmd service")
}

func cmdServiceStatus() {
	path := plistPath()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		fmt.Println("not installed")
		return
	}

	if isLoaded() {
		fmt.Println("running")
	} else {
		fmt.Println("installed but not running")
	}

	logs := logDir()
	fmt.Printf("logs: %s/\n", logs)
}

func cmdServiceLogs() {
	logs := logDir()
	errLog := filepath.Join(logs, "err.log")
	outLog := filepath.Join(logs, "out.log")

	// prefer err.log (that's where log.Printf goes), fall back to out.log
	target := errLog
	if info, err := os.Stat(errLog); err != nil || info.Size() == 0 {
		target = outLog
	}

	cmd := exec.Command("tail", "-f", "-n", "50", target)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Run()
}

func guiDomain() string {
	return fmt.Sprintf("gui/%d", os.Getuid())
}

func isLoaded() bool {
	out, err := exec.Command("launchctl", "list", plistLabel).CombinedOutput()
	if err != nil {
		return false
	}
	return !strings.Contains(string(out), "Could not find service")
}

func launchctl(args ...string) {
	cmd := exec.Command("launchctl", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		log.Fatalf("launchctl %s: %v", strings.Join(args, " "), err)
	}
}
