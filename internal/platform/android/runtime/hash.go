package runtime

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// JarSourceHashEntry is the entry inside classes.jar that records the
	// canonical SHA-256 hash of internal/platform/android/java it was built from.
	JarSourceHashEntry = "META-INF/nsgo-runtime.sha256"

	// RebuildCommand is the command developers run to rebuild the Android
	// runtime locally from internal/platform/android/java.
	RebuildCommand = "sh internal/platform/android/runtime/build.sh"
)

// DriftStatus classifies how the Java source tree compares to the prebuilt
// Android runtime artifacts.
type DriftStatus string

const (
	// DriftNone means the prebuilt runtime matches the current Java sources.
	DriftNone DriftStatus = "match"
	// DriftMismatch means the prebuilt runtime records a hash that differs from
	// the current Java sources.
	DriftMismatch DriftStatus = "mismatch"
	// DriftUntagged means the prebuilt runtime carries no embedded source hash
	// metadata (a legacy build predating META-INF/nsgo-runtime.sha256).
	DriftUntagged DriftStatus = "untagged"
)

// Drift holds the result of comparing internal/platform/android/java against
// the prebuilt Android runtime.
type Drift struct {
	Status      DriftStatus
	SourceHash  string // canonical SHA-256 of internal/platform/android/java
	RuntimeHash string // embedded SHA-256 from classes.jar
	DexHash     string // SHA-256 of classes.dex, if provided
}

// Drifted reports whether the prebuilt runtime does not match the Java sources.
func (d Drift) Drifted() bool {
	return d.Status == DriftMismatch || d.Status == DriftUntagged
}

// ShortHash returns the 12-character hex prefix used in diagnostics.
func ShortHash(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}

// Summary formats a concise, actionable diagnostic describing the drift, or
// the empty string when Status is DriftNone.
func (d Drift) Summary() string {
	switch d.Status {
	case DriftNone:
		return ""
	case DriftMismatch:
		if d.RuntimeHash != "" && d.RuntimeHash != d.SourceHash {
			return fmt.Sprintf("Android runtime drift: Java sources (%s) differ from prebuilt runtime (%s); run %q to rebuild locally",
				ShortHash(d.SourceHash), ShortHash(d.RuntimeHash), RebuildCommand)
		}
		return fmt.Sprintf("Android runtime drift: Java sources (%s) differ from prebuilt runtime; run %q to rebuild locally",
			ShortHash(d.SourceHash), RebuildCommand)
	case DriftUntagged:
		if d.DexHash != "" {
			return fmt.Sprintf("Android runtime drift: Java sources (%s) cannot be verified against untagged prebuilt runtime (classes.dex sha256:%s); run %q to rebuild locally",
				ShortHash(d.SourceHash), ShortHash(d.DexHash), RebuildCommand)
		}
		return fmt.Sprintf("Android runtime drift: Java sources (%s) cannot be verified against untagged prebuilt runtime; run %q to rebuild locally",
			ShortHash(d.SourceHash), RebuildCommand)
	default:
		return ""
	}
}

// SourceHash computes the canonical SHA-256 hash of all regular *.java files
// under javaDir. Paths are normalized to POSIX slash form, sorted in ascending
// byte order (LC_ALL=C), and serialized as:
//
//	<posix-rel-path>\x00<raw-file-bytes>\x00
//
// This matches compute_source_hash in build.sh byte for byte.
func SourceHash(javaDir string) (string, error) {
	info, err := os.Stat(javaDir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", javaDir)
	}
	var files []string
	err = filepath.WalkDir(javaDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".java") {
			return nil
		}
		rel, err := filepath.Rel(javaDir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("no Java source files found under %s", javaDir)
	}
	slices.Sort(files)

	h := sha256.New()
	var nul = [1]byte{0}
	for _, rel := range files {
		h.Write([]byte(rel))
		h.Write(nul[:])
		data, err := os.ReadFile(filepath.Join(javaDir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		h.Write(data)
		h.Write(nul[:])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ParseSHA256 trims and validates a 64-character hex SHA-256 digest, returning
// it in lowercase.
func ParseSHA256(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if len(s) != 64 {
		return "", fmt.Errorf("invalid SHA-256 digest %q (want 64 hex characters)", strings.TrimSpace(raw))
	}
	if _, err := hex.DecodeString(s); err != nil {
		return "", fmt.Errorf("invalid SHA-256 digest %q: %w", strings.TrimSpace(raw), err)
	}
	return s, nil
}

// JarSourceHash reads META-INF/nsgo-runtime.sha256 from classesJar. It returns
// ("", nil) when the entry is absent (a legacy untagged JAR).
func JarSourceHash(classesJar []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(classesJar), int64(len(classesJar)))
	if err != nil {
		return "", fmt.Errorf("read classes.jar: %w", err)
	}
	for _, f := range zr.File {
		if f.Name != JarSourceHashEntry {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", fmt.Errorf("open %s in classes.jar: %w", JarSourceHashEntry, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, 256))
		closeErr := rc.Close()
		if readErr != nil {
			return "", fmt.Errorf("read %s in classes.jar: %w", JarSourceHashEntry, readErr)
		}
		if closeErr != nil {
			return "", fmt.Errorf("close %s in classes.jar: %w", JarSourceHashEntry, closeErr)
		}
		return ParseSHA256(string(data))
	}
	return "", nil
}

// DexHash returns the SHA-256 hex digest of classesDex, or "" if empty.
func DexHash(classesDex []byte) string {
	if len(classesDex) == 0 {
		return ""
	}
	sum := sha256.Sum256(classesDex)
	return hex.EncodeToString(sum[:])
}

// CheckDrift compares the Java sources in javaDir against the runtime's classesJar and classesDex.
func CheckDrift(javaDir string, classesJar, classesDex []byte) (Drift, error) {
	sourceHash, err := SourceHash(javaDir)
	if err != nil {
		return Drift{}, err
	}
	d := Drift{SourceHash: sourceHash, DexHash: DexHash(classesDex)}
	if len(classesJar) > 0 {
		if d.RuntimeHash, err = JarSourceHash(classesJar); err != nil {
			return Drift{}, err
		}
	}
	switch d.RuntimeHash {
	case "":
		d.Status = DriftUntagged
	case d.SourceHash:
		d.Status = DriftNone
	default:
		d.Status = DriftMismatch
	}
	return d, nil
}
