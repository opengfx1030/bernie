package recipe

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func writeRelFile(dst, rel string, data []byte) error {
	out := filepath.Join(dst, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, data, 0o644)
}

func extractTarGz(r io.Reader, dst string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	defer gz.Close()
	tr, stripPrefix, prefixSet := tar.NewReader(gz), "", false
	var totalBytes int64
	var entries int
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar: %w", err)
		}
		entries++
		if entries > maxExtractedEntries {
			return fmt.Errorf("tar archive exceeds %d entries", maxExtractedEntries)
		}
		switch hdr.Typeflag {
		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("tar entry %q: symlinks and hard links are not allowed", hdr.Name)
		}
		raw := strings.ReplaceAll(hdr.Name, "\\", "/")
		if strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) {
			return fmt.Errorf("tar entry %q: absolute paths are not allowed", hdr.Name)
		}
		for _, seg := range strings.Split(raw, "/") {
			if seg == ".." {
				return fmt.Errorf("tar entry %q: path traversal is not allowed", hdr.Name)
			}
		}
		clean := path.Clean(strings.TrimPrefix(raw, "./"))
		if clean == "." {
			continue
		}
		if !prefixSet {
			prefixSet = true
			if first, _, hasSlash := strings.Cut(clean, "/"); first != "recipes" && first != "profiles" && first != "engines" && first != "engines.lock" && (hasSlash || hdr.Typeflag == tar.TypeDir) {
				stripPrefix = first + "/"
			}
		}
		rel := clean
		if stripPrefix != "" {
			if clean+"/" == stripPrefix || !strings.HasPrefix(clean, stripPrefix) {
				continue
			}
			rel = strings.TrimPrefix(clean, stripPrefix)
		}
		if !isAllowedSyncPath(rel) {
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(filepath.Join(dst, filepath.FromSlash(rel)), 0o755); err != nil {
				return err
			}
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("tar entry %q: non-regular files are not allowed", hdr.Name)
		}
		if hdr.Size > maxFileBytes {
			return fmt.Errorf("tar entry %q: file exceeds %d bytes", hdr.Name, maxFileBytes)
		}
		data, err := readLimited(tr, maxFileBytes, "tar entry "+hdr.Name)
		if err != nil {
			return err
		}
		totalBytes += int64(len(data))
		if totalBytes > maxExtractedBytes {
			return fmt.Errorf("tar archive exceeds %d bytes extracted", maxExtractedBytes)
		}
		if err := writeRelFile(dst, rel, data); err != nil {
			return err
		}
	}
}

func copyCommunityDir(src, dst string) (string, error) {
	recipesSrc := filepath.Join(src, "recipes")
	if !isDir(recipesSrc) {
		return "", fmt.Errorf("%s contains no recipes/ directory", src)
	}
	copied := map[string][]byte{}
	if fi, err := os.Lstat(filepath.Join(src, "engines.lock")); err == nil {
		if !fi.Mode().IsRegular() {
			return "", fmt.Errorf("engines.lock must be a regular file")
		}
		if data, err := readLimitedFile(filepath.Join(src, "engines.lock"), maxFileBytes); err != nil {
			return "", err
		} else {
			copied["engines.lock"] = data
		}
	}
	for _, sub := range []string{"recipes", "profiles", "engines"} {
		subSrc := filepath.Join(src, sub)
		if !isDir(subSrc) {
			continue
		}
		if err := filepath.WalkDir(subSrc, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
				return fmt.Errorf("%s: symlinks and non-regular files are not allowed", p)
			}
			rel, err := filepath.Rel(src, p)
			if err != nil {
				return err
			}
			data, err := readLimitedFile(p, maxFileBytes)
			if err == nil {
				copied[filepath.ToSlash(rel)] = data
			}
			return err
		}); err != nil {
			return "", err
		}
	}
	h := sha256.New()
	for _, rel := range sortedKeys(copied) {
		h.Write([]byte(rel + "\x00"))
		h.Write(copied[rel])
		h.Write([]byte{0})
		if err := writeRelFile(dst, rel, copied[rel]); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func isAllowedSyncPath(rel string) bool {
	return rel == "engines.lock" ||
		rel == "engines" || strings.HasPrefix(rel, "engines/") ||
		rel == "profiles" || strings.HasPrefix(rel, "profiles/") ||
		rel == "recipes" || strings.HasPrefix(rel, "recipes/")
}

func swapDir(stage, target string) error {
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return os.Rename(stage, target)
	}
	backup := target + ".old-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		_ = os.Rename(backup, target)
		return err
	}
	return os.RemoveAll(backup)
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }
