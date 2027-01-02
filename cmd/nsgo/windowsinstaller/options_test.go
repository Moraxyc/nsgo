package windowsinstaller

import "testing"

func TestInstallerArgumentsKeepTheLastDirectory(t *testing.T) {
	for _, raw := range []string{`"C:\下载\setup.exe" /S /LANG=2052 /D=C:\日本語  folder`, `"C:\下载\setup.exe" /S /LANG=2052 "/D=C:\日本語  folder"`, `"C:\下载\setup.exe" /S /LANG=2052 /D="C:\日本語  folder"`} {
		got, err := arguments([]string{"/S", "/LANG=2052", "/D=C:\\日本語", "folder"}, raw)
		if err != nil || !got.silent || got.language != 2052 || got.directory != `C:\日本語  folder` {
			t.Errorf("arguments(%q) = %+v, %v", raw, got, err)
		}
	}
	// winget's manifest names its package before the directory, which takes the rest of the line.
	got, err := arguments([]string{"/S", "/WINGET=Example.Hello", `/D=C:\Apps\Hello`}, `setup.exe /S /WINGET=Example.Hello /D=C:\Apps\Hello`)
	if err != nil || !got.silent || got.winget != "Example.Hello" || got.directory != `C:\Apps\Hello` {
		t.Errorf("winget's arguments = %+v, %v", got, err)
	}
	for _, args := range [][]string{{"/D="}, {"/WINGET="}, {"/LANG=unknown"}, {"/LANG=0"}, {"/unexpected"}} {
		if _, err := arguments(args, ""); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
func TestInstallerLanguageDoesNotRenameTheInstallation(t *testing.T) {
	m := Manifest{Name: "Stable folder", Names: []Name{{Language: 0x0409, Text: "English Name"}, {Language: 0x0804, Text: "中文名称"}}}
	words := installerWords(m, 0x0804)
	if words.Install != "安装" || words.Cancel != "取消" || words.Close != "关闭" || displayName(m, 0x0804) != "中文名称" {
		t.Fatalf("Chinese UI selection: %+v", words)
	}
	if m.Name != "Stable folder" {
		t.Fatal("choosing a UI language renamed the installation")
	}
}

// TestFolderVerbLabel names the folder verb after the app in the installer's language where the app has a name in it, and in English elsewhere.
func TestFolderVerbLabel(t *testing.T) {
	m := Manifest{ID: "dev.example.flow", Name: "Flow", Names: []Name{{Language: 0x0409, Text: "Flow"}, {Language: 0x0804, Text: "流程"}, {Language: 0x0404, Text: "流程"}}}
	for language, want := range map[uint16]string{0x0409: "Open with Flow", 0x0804: "用 流程 打开", 0x0404: "以 流程 開啟", 0x0407: "Open with Flow"} {
		if got := openWithLabel(m, language); got != want {
			t.Errorf("openWithLabel(%#x) = %q, want %q", language, got, want)
		}
	}
	if got, want := m.FolderVerbKey(), `Software\Classes\Directory\shell\dev.example.flow`; got != want {
		t.Errorf("FolderVerbKey = %q, want %q", got, want)
	}
}
