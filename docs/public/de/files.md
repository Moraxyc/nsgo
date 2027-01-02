---
title: Dateien und Speicher
description: Dateien und Fotos auswählen und speichern, gebündelte Assets lesen, Daten speichern, über die Cloud synchronisieren und Geheimnisse aufbewahren.
group: Plattformfunktionen
order: 65
---

## Fotos und Dateien

`cx.PickImages` zeigt die Fotoauswahl des Systems:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` öffnet die Kamera; `cx.Env().CanTakePhoto` sagt, ob es eine gibt.
- `cx.ScanCode` scannt einen QR-Code oder Barcode; behandle seinen Text als nicht vertrauenswürdig. Er braucht `NSCameraUsageDescription` und die Android-Berechtigung `CAMERA`.
- `cx.PickFiles` wählt Dateien, `cx.PickDirectories` Ordner, und `cx.SaveFile` zeigt einen Speichern-Dialog. `SaveOptions.Accept` kann ein Ziel vor dem Schreiben ablehnen.
- Mit `Multiple` liefern `PickFiles`, `PickMedia` und `PickDirectories` alles, was der Nutzer gewählt hat, sofern du kein `Limit` setzt. `PickImages` hält jedes Bild im Speicher und endet deshalb bei `core.MaxPicked` (100), wenn `Limit` nichts anderes sagt. Die meisten Systemdialoge lassen mehr als das Limit zu: `OnOverLimit` nennt dir dann die gewählte Anzahl, bevor `done` die ersten erhält. Manche Systemauswahlen haben eine eigene Grenze, etwa 500 unter HarmonyOS und 100 in Mini-Programmen.
- `PickDirectoriesOptions.Persist` behält den Zugriff auf einen Ordner über Starts hinweg: Sichere sein `Token` und öffne ihn später mit `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` lässt die App mit `Create`, `Mkdir`, `Rename` und `Remove` des `Directory` in den Ordner schreiben, auch unter Android, wo der Ordner keinen `Path` hat; dort ruft man sie außerhalb der Goroutine der App auf und benennt nur innerhalb eines Ordners um. Ohne `Write` schlagen sie mit `fs.ErrPermission` fehl, und im Web lässt sich nicht in einen Ordner schreiben.
- Unter Android kann ein Ordner Dateien enthalten, deren Größe ihr Anbieter nicht nennt, etwa manche in der Cloud: `Size()` ihrer `fs.FileInfo` ist dann -1, und 0 nur bei einer leeren Datei. Lass eine solche Datei aus einer Summe heraus oder zeige ihren Fortschritt ohne Gesamtgröße.
- `cx.PickScreenColor` wählt eine Farbe von irgendwo auf dem Bildschirm.

Tests beantworten Auswahldialoge anstelle der System-UI, über `app.PickImages`, `app.PickFiles` und Ähnliche.

### Fotos speichern

`mobile.SavePhoto` fügt auf iOS und Android ein Bild zur Fotomediathek hinzu. iOS braucht `NSPhotoLibraryAddUsageDescription`. Auf Desktops nutze `cx.SaveFile`.

### Gebündelte Assets

Dateien unter `resources/` werden mit der App ausgeliefert. Lies eine mit `cx.ReadAsset("asset:maps/level.bin", done)`; eine fehlende Datei liefert `core.ErrAssetNotFound`.

Dotfiles und Dateien, die wie Zugangsdaten aussehen, etwa `*.pem` oder `credentials.json`, werden beim Paketieren abgelehnt. Liste eine sichere ausdrücklich:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Speicher

`cx.Storage()` hält Strings nach Schlüssel, auf dem Gerät:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Lesevorgänge folgen Änderungen. `SetItem` schlägt fehl, wenn ein Wert den Speicher über das Kontingent wachsen ließe, standardmäßig 5 MiB.
- `cx.DataDir()` und `cx.CacheDir()` halten größere Dateien; `cx.LogsDir()` hält Logs.
- Im Web ist der Speicher `localStorage`; setze [`web.storage: indexeddb`](web.md#webspeicher) für mehr.
- Der Speicher ist nicht verschlüsselt: Bewahre Tokens in [Geheimnissen](#geheimnisse) auf.

### Die Ordner des Nutzers

`desktop.UserDir` gibt auf Desktops den Ordner Dokumente, Downloads, Schreibtisch, Bilder, Musik oder Filme zurück. Anderswo schlägt es fehl, und die App fragt stattdessen mit einer Auswahl:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Absturzberichte

Release-Builds behalten Absturz-Traces. `cx.CrashReports()` listet sie beim nächsten Start; `Open()` liest einen und `Acknowledge()` löscht ihn.

## Speicherplatz

`cx.DiskSpace` meldet gesamten und freien Platz. Apple-Builds müssen in `apple.privacy.accessed_apis` einen Grund deklarieren ([Gründe von Apple](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Cloud-Speicher

Das Paket `cloud` synchronisiert kleine Einträge und Dateien zwischen Geräten, mit iCloud auf Apple-Plattformen und Play Games Saved Games auf Android:

```go
if cx.Env().CanUseCloudStorage() {
	cloud.WriteFile(cx, "saves/slot1.sav", saveBytes, func(err error) {
		if err != nil {
			status.Set(err.Error())
		}
	})
}

cloud.WatchChanges(cx, func(ev cloud.ChangeEvent) {
	reload(ev.Keys, ev.Files)
})

cloud.OnConflict(cx, func(c cloud.Conflict) {
	_ = c.Resolve(mergeSaves(c.Local, c.Remote))
})
```

Aktiviere iCloud in `nsgo.yaml`; das Signierprofil muss es erlauben:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Ohne Backend, wie unter Windows, Linux und im Web, geben Aufrufe `cloud.ErrUnavailable` zurück. Auf Steam synchronisiert Auto-Cloud `cx.DataDir()` ohne Code.

## Geheimnisse

`cx.Secrets()` bewahrt Tokens und Passwörter im sicheren Speicher des Systems auf. Aufrufe können warten, führe sie also auf einer Goroutine aus:

```go
secrets := cx.Secrets()
go func() {
	token, ok, err := secrets.Get("refresh-token")
	cx.Post(func() {
		if err == nil && ok {
			login(token)
		}
	})
}()
```

| Plattform | Wo ein Geheimnis aufbewahrt wird |
| --- | --- |
| macOS | Ein generisches Passwort im Anmelde-Schlüsselbund: `kSecAttrService` ist der Dienst, `kSecAttrAccount` das Konto |
| iOS, tvOS, watchOS | Ein generisches Passwort im Schlüsselbund, auf dieselbe Weise |
| Windows | Eine generische Anmeldeinformation der Anmeldeinformationsverwaltung, deren Ziel `service/account` ist, höchstens 2560 Bytes |
| Linux | Ein Element des Secret Service (GNOME Keyring, KWallet) mit den Attributen `service` und `account`; nicht verfügbar, wo die Sitzung keinen ausführt oder er keinen Standard-Schlüsselbund hat |
| Android | Verschlüsselt mit einem AES-Schlüssel des Android Keystore, in den privaten Dateien der App, außerhalb von Backups; Lesevorgänge greifen außerdem auf Werte zurück, die `expo-secure-store` in seine `SecureStore`-`SharedPreferences` verschlüsselt hat |
| WeChat-Miniprogramme | Von der Plattform verschlüsselter Speicher (`wx.setStorage` / `wx.getStorage` mit `encrypt: true`, Basisbibliothek 2.21.3+); auf älteren Basisbibliotheken nicht verfügbar |
| Web, andere Miniprogramme | Nicht verfügbar (`core.ErrSecretsUnavailable`): Browser haben keinen vom Betriebssystem geschützten clientseitigen Geheimnisspeicher (bewahre Websitzungen in vom Server gesetzten `HttpOnly`-Cookies auf), und QQ-, Alipay- und Douyin-Miniprogrammen fehlt verschlüsselter Speicher |

Kommst du von einem anderen Framework? Setze `Service`, und auf Apple `AccessGroup`, um die Einträge zu lesen, die es geschrieben hat:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

Tests halten Geheimnisse im Speicher, in `app.Secrets`.
