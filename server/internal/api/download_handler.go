package api

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	log "github.com/sirupsen/logrus"
)

var validIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// validID 校验漫画/章节 ID，防止路径穿越与参数注入。
func validID(s string) bool { return validIDRe.MatchString(s) }

// normalizeFormat 校验下载格式白名单，空值默认为 jpg。
func normalizeFormat(f string) (string, bool) {
	f = strings.ToLower(strings.TrimSpace(f))
	if f == "" {
		f = "jpg"
	}
	switch f {
	case "jpg", "jpeg", "png", "webp":
		return f, true
	}
	return "", false
}

func (r *Router) processDownload(downloadID int, comicID string, format string, chapters []string, authHeader string) {
	ctx, cancel := context.WithCancel(context.Background())
	r.registerCancel(downloadID, cancel)
	defer func() {
		r.unregisterCancel(downloadID)
		cancel()
	}()

	// 并发控制：等待空闲槽位，排队期间可被取消
	select {
	case r.dlSem <- struct{}{}:
		defer func() { <-r.dlSem }()
	case <-ctx.Done():
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}

	r.db.UpdateDownload(downloadID, "downloading", 0, 0)

	client := r.client
	if authHeader != "" {
		client = r.client.WithAuth(authHeader)
	}

	comic, err := client.GetComicDetail(comicID)
	if err != nil {
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}

	safeTitle := sanitizeFilename(comic.Title)
	if safeTitle == "" {
		safeTitle = comicID
	}
	baseDir, err := filepath.Abs(r.config.Download.Dir)
	if err != nil {
		log.Errorf("Resolve download dir failed: %v", err)
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}
	comicDir := filepath.Join(baseDir, safeTitle+"_"+comicID)
	if !isWithin(baseDir, comicDir) {
		log.Errorf("Invalid download path: %s", comicDir)
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}

	targetFmt := format
	if targetFmt == "" {
		targetFmt = "jpg"
	}

	// 未指定章节则默认全部章节
	selected := chapters
	if len(selected) == 0 {
		for _, ch := range comic.Chapters {
			selected = append(selected, ch.ID)
		}
	}

	// 调用官方 Python jmcomic 库下载（自动处理图片重组/格式转换）
	scriptPath, err := filepath.Abs("download_jm.py")
	if err != nil {
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}
	if err := os.MkdirAll(comicDir, 0755); err != nil {
		log.Errorf("Create download dir failed: %v", err)
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}
	args := append([]string{scriptPath, comicID, comicDir, targetFmt}, selected...)
	cmd := exec.CommandContext(ctx, "python", args...)
	cmd.Dir = comicDir // 设置工作目录为下载目录
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		// 已被用户取消，状态由 CancelDownload 置为 failed，不再覆盖
		log.Infof("Download cancelled: %d", downloadID)
		return
	}
	if err != nil {
		log.Errorf("Python download failed: %v, output: %s", err, string(out))
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}

	var result struct {
		Success bool   `json:"success"`
		Count   int    `json:"count"`
		Dir     string `json:"dir"`
		Error   string `json:"error"`
	}
	// 从输出中提取最后一行 JSON
	outputStr := string(out)
	// 找到第一个 { 开始的 JSON
	jsonStart := strings.LastIndex(outputStr, "{")
	jsonEnd := strings.LastIndex(outputStr, "}")
	if jsonStart >= 0 && jsonEnd > jsonStart {
		jsonStr := outputStr[jsonStart : jsonEnd+1]
		if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
			log.Errorf("Parse python output failed: %v, json: %s", err, jsonStr)
			r.db.UpdateDownload(downloadID, "failed", 0, 0)
			return
		}
	} else {
		log.Errorf("No JSON in python output: %s", outputStr[:min(200, len(outputStr))])
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}

	if !result.Success {
		log.Errorf("Download failed: %s", result.Error)
		r.db.UpdateDownload(downloadID, "failed", 0, 0)
		return
	}

	// 校验 Python 返回的目录仍在下载目录内
	dir := result.Dir
	if dir == "" {
		dir = comicDir
	}
	if !r.isInsideDownloadDir(dir) {
		dir = comicDir
	}

	r.db.SetDownloadTotal(downloadID, result.Count)
	r.db.UpdateDownload(downloadID, "completed", 100, result.Count)
	r.db.SetDownloadPath(downloadID, dir)
	log.Infof("Download completed: %s -> %s (%d images)", comic.Title, dir, result.Count)
}

func (r *Router) registerCancel(id int, cancel context.CancelFunc) {
	r.dlMu.Lock()
	r.dlCancel[id] = cancel
	r.dlMu.Unlock()
}

func (r *Router) unregisterCancel(id int) {
	r.dlMu.Lock()
	delete(r.dlCancel, id)
	r.dlMu.Unlock()
}

func (r *Router) cancelDownload(id int) {
	r.dlMu.Lock()
	cancel, ok := r.dlCancel[id]
	r.dlMu.Unlock()
	if ok {
		cancel()
	}
}

// isInsideDownloadDir 判断路径是否位于下载目录内
func (r *Router) isInsideDownloadDir(p string) bool {
	base, err := filepath.Abs(r.config.Download.Dir)
	if err != nil {
		return false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	return isWithin(base, abs)
}

// isWithin 判断 target 是否位于 base 目录之内（不含 base 本身）
func isWithin(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, ch := range name {
		if ch < 32 || ch == 127 {
			continue
		}
		if strings.ContainsRune(`<>:"/\|?*`, ch) {
			b.WriteRune('_')
			continue
		}
		b.WriteRune(ch)
	}
	out := strings.Trim(b.String(), ". ")
	if out == "" || out == "." || out == ".." {
		return ""
	}
	return out
}
