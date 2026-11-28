package services

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nulijiazaizhong/ETS2-TruckersMP-API/internal/config"
)

type GameVersionReader struct {
	cfg config.DepotDownloaderConfig
	run func(context.Context, string, string, ...string) ([]byte, error)
}

func NewGameVersionReader(cfg config.DepotDownloaderConfig) *GameVersionReader {
	return &GameVersionReader{cfg: cfg, run: runCommand}
}

func (r *GameVersionReader) Read(ctx context.Context) (map[string]string, error) {
	if !r.cfg.Enabled {
		return nil, nil
	}
	if r.cfg.Username == "" || r.cfg.Password == "" {
		return nil, fmt.Errorf("Steam credentials are required when DepotDownloader is enabled")
	}
	result := make(map[string]string, len(r.cfg.Games))
	for _, game := range r.cfg.Games {
		version, err := r.readGame(ctx, game)
		if err != nil {
			return nil, fmt.Errorf("read %s version: %w", game.Key, err)
		}
		result[game.Key] = version
	}
	return result, nil
}

func (r *GameVersionReader) readGame(ctx context.Context, game config.SteamVersionGameConfig) (string, error) {
	if game.Key == "" || game.AppID <= 0 || game.DepotID <= 0 || game.Executable == "" || len(game.FileRules) == 0 {
		return "", fmt.Errorf("invalid game version configuration")
	}
	if r.cfg.Path == "" || r.cfg.Execute == "" || r.cfg.ExifTool == "" || r.cfg.WorkDir == "" {
		return "", fmt.Errorf("incomplete DepotDownloader configuration")
	}

	gameDir := filepath.Join(r.cfg.WorkDir, game.Key)
	if err := os.RemoveAll(gameDir); err != nil {
		return "", fmt.Errorf("clean download directory: %w", err)
	}
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		return "", fmt.Errorf("create download directory: %w", err)
	}
	defer os.RemoveAll(gameDir)

	fileList := filepath.Join(gameDir, "file.txt")
	if err := os.WriteFile(fileList, []byte(strings.Join(game.FileRules, "\n")+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write file list: %w", err)
	}

	timeout := r.cfg.Timeout.Duration
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	downloadCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	depotDownloader := filepath.Join(r.cfg.Path, r.cfg.Execute)
	args := []string{
		"-app", fmt.Sprint(game.AppID),
		"-depot", fmt.Sprint(game.DepotID),
		"-filelist", fileList,
		"-dir", gameDir,
		"-remember-password",
		"-username", r.cfg.Username,
		"-password", r.cfg.Password,
	}
	output, downloadErr := r.run(downloadCtx, depotDownloader, r.cfg.WorkDir, args...)
	if downloadErr != nil {
		text := string(output)
		if !strings.Contains(text, "100.00%") || !strings.Contains(text, "Total downloaded:") {
			return "", fmt.Errorf("DepotDownloader failed: %w: %s", downloadErr, strings.TrimSpace(text))
		}
		slog.WarnContext(ctx, "DepotDownloader exited after completed download", "game", game.Key, "error", downloadErr)
	}

	executable, err := findDownloadedExecutable(gameDir, game.Executable)
	if err != nil {
		return "", err
	}
	output, err = r.run(ctx, r.cfg.ExifTool, gameDir, "-ProductVersion", executable, "-S3")
	if err != nil {
		return "", fmt.Errorf("ExifTool failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	version := strings.TrimSpace(string(output))
	if version == "" {
		return "", fmt.Errorf("empty ProductVersion for %s", game.Executable)
	}
	if game.VersionSuffix != "" && !strings.HasSuffix(version, game.VersionSuffix) {
		version += game.VersionSuffix
	}
	return version, nil
}

func findDownloadedExecutable(root, target string) (string, error) {
	target = strings.TrimPrefix(filepath.ToSlash(target), "/")
	var found string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || found != "" {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(strings.ToLower(filepath.ToSlash(relative)), strings.ToLower(target)) {
			found = path
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("search downloaded executable: %w", err)
	}
	if found == "" {
		return "", fmt.Errorf("downloaded executable %s was not found", target)
	}
	return found, nil
}

func runCommand(ctx context.Context, name, dir string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = dir
	return command.CombinedOutput()
}
