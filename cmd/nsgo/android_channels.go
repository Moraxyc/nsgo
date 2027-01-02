package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
	androidruntime "github.com/nsgo-dev/nsgo/internal/platform/android/runtime"
)

// resolveAndroidChannels resolves build's -android-channel flag ("all", a
// single channel name, or comma-separated names) against nsgo.yaml's
// android.channels.
func (p *project) resolveAndroidChannels() ([]string, error) {
	raw := strings.TrimSpace(p.androidChannel)
	if raw == "" {
		return nil, nil
	}
	if len(p.Android.Channels) == 0 {
		return nil, fmt.Errorf("-android-channel %q: no channels configured under android.channels in nsgo.yaml", raw)
	}
	configured := make([]string, 0, len(p.Android.Channels))
	for name := range p.Android.Channels {
		configured = append(configured, name)
	}
	slices.Sort(configured)

	seen := map[string]bool{}
	var out []string
	for _, part := range splitList(raw) {
		name := strings.ToLower(part)
		if name == "all" {
			for _, ch := range configured {
				if !seen[ch] {
					seen[ch] = true
					out = append(out, ch)
				}
			}
			continue
		}
		if _, ok := p.Android.Channels[name]; !ok {
			return nil, fmt.Errorf("-android-channel: unknown channel %q; configured android.channels: %s", part, strings.Join(configured, ", "))
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("-android-channel: name at least one channel or all")
	}
	return out, nil
}

func checkAndroidChannelTargets(targets []string) error {
	if slices.Contains(targets, "android_universal") {
		return errors.New("-android-channel writes per-store APKs; target android_arm64 or android_x64 instead of android_universal")
	}
	for _, t := range targets {
		if t == "android_arm64" || t == "android_x64" {
			return nil
		}
	}
	return errors.New("-android-channel requires an Android APK target (android_arm64 or android_x64)")
}

func channelHasPackageOverrides(c androidChannel) bool {
	return c.MinSDK > 0 || c.TargetSDK > 0 || len(c.ExcludeResources) > 0
}

// releaseAndroidChannels builds one signed APK per selected android.channels
// entry, compiling the Go binary once and stamping channels without overrides
// directly into the APK Signature Scheme v2 Signing Block without re-signing.
func releaseAndroidChannels(ctx context.Context, p *project, dir, target, goarch string) error {
	channels, err := p.resolveAndroidChannels()
	if err != nil {
		return err
	}
	built, err := buildAndroidChannelAPKs(ctx, p, dir, goarch, channels)
	if err != nil {
		return err
	}
	for _, name := range channels {
		if err := p.releaseCopy(built[name], p.releaseName(target, "-"+name+".apk")); err != nil {
			return err
		}
	}
	return nil
}

func buildAndroidChannelAPKs(ctx context.Context, p *project, dir, goarch string, channels []string) (map[string]string, error) {
	files, err := androidRuntimeFiles(ctx, p)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "nsgo-android-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	app, abi, err := buildAndroidBinary(ctx, p, tmp, goarch)
	if err != nil {
		return nil, err
	}
	ghostty, err := androidGhosttyLibrary(ctx, p, goarch, abi)
	if err != nil {
		return nil, err
	}
	libraries, err := androidLibraries(ctx, p, goarch, app)
	if err != nil {
		return nil, err
	}
	files = append(files, apk.File{Name: "lib/" + abi + "/libnsgo.so", Data: app})
	if ghostty.Data != nil {
		files = append(files, ghostty)
	}
	return writeAndroidChannelAPKs(ctx, p, dir, files, libraries, channels)
}

func writeAndroidChannelAPKs(ctx context.Context, p *project, dir string, baseFiles []apk.File, libraries []string, channels []string) (map[string]string, error) {
	stage(ctx, "packaging %d Android channel APK(s)", len(channels))
	key, err := releaseKey(ctx, p)
	if err != nil {
		return nil, err
	}
	baseManifest, err := androidBaseManifest(p, libraries, "")
	if err != nil {
		return nil, err
	}

	var stampOnly, custom []string
	for _, name := range channels {
		if channelHasPackageOverrides(p.Android.Channels[name]) {
			custom = append(custom, name)
		} else {
			stampOnly = append(stampOnly, name)
		}
	}

	out := make(map[string]string, len(channels))

	if len(stampOnly) > 0 {
		files, err := appendAndroidResources(p, baseFiles, "")
		if err != nil {
			return nil, err
		}
		var baseBuf bytes.Buffer
		if err := apk.Write(&baseBuf, androidruntime.Manifest, baseManifest, files, key); err != nil {
			return nil, err
		}
		baseBytes := baseBuf.Bytes()
		for _, name := range stampOnly {
			stamped, err := apk.StampChannel(baseBytes, name)
			if err != nil {
				return nil, fmt.Errorf("channel %s: %w", name, err)
			}
			apkPath := filepath.Join(dir, p.Name+"-"+name+".apk")
			if err := os.WriteFile(apkPath, stamped, 0o644); err != nil {
				return nil, err
			}
			out[name] = apkPath
		}
	}

	for _, name := range custom {
		ch := p.Android.Channels[name]
		cp := *p
		cp.androidExtraExcludes = ch.ExcludeResources
		files, err := appendAndroidResources(&cp, baseFiles, "")
		if err != nil {
			return nil, fmt.Errorf("channel %s: %w", name, err)
		}
		m := baseManifest
		if ch.MinSDK > 0 {
			m.MinSDK = ch.MinSDK
		}
		if ch.TargetSDK > 0 {
			m.TargetSDK = ch.TargetSDK
		}
		m.InstallChannel = name
		apkPath := filepath.Join(dir, p.Name+"-"+name+".apk")
		f, err := os.Create(apkPath)
		if err != nil {
			return nil, err
		}
		err = apk.Write(f, androidruntime.Manifest, m, files, key)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, fmt.Errorf("channel %s: %w", name, err)
		}
		out[name] = apkPath
	}

	return out, nil
}

func appendAndroidResources(p *project, baseFiles []apk.File, hostConfig string) ([]apk.File, error) {
	files := slices.Clone(baseFiles)
	if hostConfig != "" {
		files = append(files, apk.File{Name: "assets/__nsgo_android_host", Data: []byte(hostConfig)})
	}
	err := walkMobileResources(p, func(rel string, data []byte) error {
		if hostConfig != "" && rel == "__nsgo_android_host" {
			return errors.New("resources/__nsgo_android_host is reserved by the Android development runtime")
		}
		files = append(files, apk.File{Name: "assets/" + rel, Data: data, Stored: storedAndroidAsset(rel)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// storedAndroidAsset reports whether a resource goes into the APK uncompressed: sound and video, as aapt2 and bundletool keep them, and FLAC. Players and core.Scope.OpenAsset then read any part of it in place.
func storedAndroidAsset(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".aac", ".amr", ".flac", ".m4a", ".mid", ".midi", ".mp2", ".mp3", ".ogg", ".opus", ".wav",
		".3gp", ".m4v", ".mkv", ".mp4", ".mpeg", ".mpg", ".webm":
		return true
	}
	return false
}

func androidBaseManifest(p *project, libraries []string, hostConfig string) (apk.Manifest, error) {
	img, err := p.androidIconImage()
	if err != nil {
		return apk.Manifest{}, err
	}
	var icon []byte
	if img != nil {
		icon = scaledPNG(img, apk.IconSize)
	}
	adaptive, legacy, err := p.androidAdaptiveIcon()
	if err != nil {
		return apk.Manifest{}, err
	}
	if icon == nil && legacy != nil {
		icon = scaledPNG(legacy, apk.IconSize)
	}
	launch, err := p.androidLaunchScreen()
	if err != nil {
		return apk.Manifest{}, err
	}
	names, err := p.appNames()
	if err != nil {
		return apk.Manifest{}, err
	}
	widgets, err := p.androidWidgets()
	if err != nil {
		return apk.Manifest{}, err
	}
	shortcuts := make([]apk.Shortcut, len(p.Shortcuts))
	for i, s := range p.Shortcuts {
		shortcuts[i] = apk.Shortcut{
			ID:       s.ID,
			Title:    s.Title,
			Subtitle: s.Subtitle,
			Icon:     s.Icon,
			Link:     s.Link,
		}
	}
	return apk.Manifest{
		Widgets:                 widgets,
		Package:                 p.ID,
		Label:                   p.Name,
		Names:                   names.android(),
		VersionName:             p.Version,
		URLSchemes:              p.URLSchemes,
		AppLinks:                p.AppLinks,
		FileTypes:               p.androidFileTypes(),
		Shortcuts:               shortcuts,
		ShareTypes:              p.Android.ShareTypes,
		VersionCode:             p.VersionCode(),
		Icon:                    icon,
		Adaptive:                adaptive,
		Theme:                   androidThemes[p.Appearance],
		Launch:                  launch,
		Debuggable:              androidDebuggable(p) || hostConfig != "",
		CrashReportBuild:        crashReportBuild(p),
		PlayIntegrityProject:    p.Android.PlayIntegrityProject,
		Permissions:             p.androidPermissions(),
		MinSDK:                  p.Android.MinSDK,
		TargetSDK:               p.Android.TargetSDK,
		ScreenOrientation:       p.Android.ScreenOrientation,
		LoopbackCleartext:       p.Android.LoopbackCleartext,
		Cleartext:               p.Android.UsesCleartextTraffic,
		NoBackup:                !p.Android.AllowsBackup(),
		Overlay:                 p.androidOverlay(),
		Recording:               p.Android.Recording,
		Motion:                  p.Android.BackgroundMotion,
		Location:                p.androidLocation(),
		Libraries:               libraries,
		Game:                    p.Game,
		Gamepad:                 p.Gamepad,
		PlayGamesServerClientID: p.Android.PlayGames.ServerClientID,
		BackgroundDownloads:     p.Android.BackgroundDownloads,
		DataSync:                p.Android.DataSync,
		MediaPlayback:           p.Android.MediaPlayback,
		BackgroundRefresh:       p.Background.Refresh,
		BackgroundProcessing:    p.Background.Processing,
		UnifiedPush:             p.Android.Push != "",
		FCM:                     apk.FCM{VAPID: p.Android.FCM.VAPID, Endpoint: p.Android.FCM.Endpoint},
	}, nil
}
