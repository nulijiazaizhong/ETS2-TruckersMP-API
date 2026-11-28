package services

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
)

func TestGameVersionReaderWithFullFileRule(t *testing.T) {
	workDir := t.TempDir()
	cfg := config.DepotDownloaderConfig{
		Enabled: true, Timeout: config.Duration{Duration: time.Minute}, WorkDir: workDir,
		Path: "/opt/depot-downloader", Execute: "DepotDownloader", ExifTool: "/usr/bin/exiftool",
		Username: "test-user", Password: "test-password",
		Games: []config.SteamVersionGameConfig{{
			Key: "ets2", AppID: 227300, DepotID: 227302,
			Executable:    "bin/win_x64/eurotrucks2.exe",
			FileRules:     []string{"bin/win_x64/eurotrucks2.exe"},
			VersionSuffix: "s",
		}},
	}
	reader := NewGameVersionReader(cfg)
	calls := 0
	reader.run = func(_ context.Context, _ string, dir string, args ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			fileList := argValue(args, "-filelist")
			content, err := os.ReadFile(fileList)
			if err != nil {
				t.Fatalf("read generated file list: %v", err)
			}
			if string(content) != "bin/win_x64/eurotrucks2.exe\n" {
				t.Fatalf("unexpected file list %q", content)
			}
			executable := filepath.Join(dir, "ets2", "depots", "227302", "123", "bin", "win_x64", "eurotrucks2.exe")
			if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
				t.Fatalf("create fixture directory: %v", err)
			}
			if err := os.WriteFile(executable, []byte("fixture"), 0o600); err != nil {
				t.Fatalf("create fixture executable: %v", err)
			}
			return []byte("100.00%\nTotal downloaded: 7 bytes\n"), errors.New("exit status 1")
		}
		return []byte("1.62.3.3\n"), nil
	}

	version, err := reader.Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if version["ets2"] != "1.62.3.3s" {
		t.Fatalf("version = %q, want %q", version["ets2"], "1.62.3.3s")
	}
}

func argValue(args []string, name string) string {
	for index, arg := range args {
		if arg == name && index+1 < len(args) {
			return args[index+1]
		}
	}
	return ""
}
