---
title: File e archiviazione
description: Scegli e salva file e foto, leggi le risorse incluse, archivia dati, sincronizza tramite cloud e conserva segreti.
group: Funzionalità di piattaforma
order: 65
---

## Foto e file

`cx.PickImages` mostra il selettore di foto del sistema:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` apre la fotocamera; `cx.Env().CanTakePhoto` dice se ce n'è una.
- `cx.ScanCode` scansiona un QR code o un codice a barre; considera il suo testo non attendibile. Richiede `NSCameraUsageDescription` e il permesso `CAMERA` di Android.
- `cx.PickFiles` sceglie file, `cx.PickDirectories` cartelle, e `cx.SaveFile` mostra un dialogo di salvataggio. `SaveOptions.Accept` può rifiutare una destinazione prima di scrivere.
- Con `Multiple`, `PickFiles`, `PickMedia` e `PickDirectories` restituiscono tutto ciò che l'utente ha scelto, a meno che tu non imposti un `Limit`. `PickImages` tiene ogni immagine in memoria, quindi si ferma a `core.MaxPicked` (100) se `Limit` non dice altro. La maggior parte dei dialoghi di sistema lascia scegliere più del limite: `OnOverLimit` ti dice allora quanti ne sono stati scelti, prima che `done` riceva i primi. I selettori di alcuni sistemi hanno un limite proprio, come 500 su HarmonyOS e 100 nei mini programmi.
- `PickDirectoriesOptions.Persist` mantiene l'accesso a una cartella tra un avvio e l'altro: salva il suo `Token`, poi riaprila con `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` permette all'app di scrivere nella cartella con `Create`, `Mkdir`, `Rename` e `Remove` del `Directory`, anche su Android, dove la cartella non ha un `Path`; lì chiamali fuori dalla goroutine dell'app e rinomina solo all'interno della stessa cartella. Senza `Write` falliscono con `fs.ErrPermission`, e il web non può scrivere in una cartella.
- Su Android una cartella può contenere file di cui il provider non indica la dimensione, come alcuni nel cloud: `Size()` della loro `fs.FileInfo` è -1, e 0 solo per un file vuoto. Lascia un file simile fuori da un totale, o mostrane l'avanzamento senza totale.
- `cx.PickScreenColor` sceglie un colore da qualsiasi punto dello schermo.

I test rispondono ai selettori al posto dell'interfaccia di sistema, tramite `app.PickImages`, `app.PickFiles` e simili.

### Salvare foto

`mobile.SavePhoto` aggiunge un'immagine alla libreria foto su iOS e Android. iOS richiede `NSPhotoLibraryAddUsageDescription`. Su desktop, usa `cx.SaveFile`.

### Risorse incluse

I file in `resources/` vengono distribuiti con l'app. Leggine uno con `cx.ReadAsset("asset:maps/level.bin", done)`; un file mancante dà `core.ErrAssetNotFound`.

I file nascosti e quelli che sembrano credenziali, come `*.pem` o `credentials.json`, vengono rifiutati all'impacchettamento. Elenca esplicitamente un file sicuro:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Archiviazione

`cx.Storage()` conserva stringhe per chiave, sul dispositivo:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Le letture seguono le modifiche. `SetItem` fallisce quando un valore farebbe crescere l'archiviazione oltre la quota, 5 MiB per impostazione predefinita.
- `cx.DataDir()` e `cx.CacheDir()` contengono file più grandi; `cx.LogsDir()` i log.
- Sul web, l'archiviazione è `localStorage`; imposta [`web.storage: indexeddb`](web.md#archiviazione-web) per averne di più.
- L'archiviazione non è cifrata: tieni i token nei [segreti](#segreti).

### Le cartelle dell'utente

`desktop.UserDir` restituisce la cartella Documenti, Download, Scrivania, Immagini, Musica o Video su desktop. Altrove fallisce, e l'app chiede invece con un selettore:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Rapporti di arresto anomalo

Le build di rilascio conservano le tracce degli arresti anomali. `cx.CrashReports()` le elenca al successivo avvio; `Open()` ne legge una e `Acknowledge()` la elimina.

## Spazio su disco

`cx.DiskSpace` riporta lo spazio totale e disponibile. Le build Apple devono dichiarare un motivo in `apple.privacy.accessed_apis` ([motivi di Apple](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Archiviazione cloud

Il package `cloud` sincronizza piccole voci e file tra dispositivi, con iCloud sulle piattaforme Apple e Play Games Saved Games su Android:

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

Abilita iCloud in `nsgo.yaml`; il profilo di firma deve permetterlo:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Senza backend, come su Windows, Linux e web, le chiamate restituiscono `cloud.ErrUnavailable`. Su Steam, Auto-Cloud sincronizza `cx.DataDir()` senza codice.

## Segreti

`cx.Secrets()` conserva token e password nell'archivio sicuro del sistema. Le chiamate possono attendere, quindi eseguile su una goroutine:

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

| Piattaforma | Dove viene conservato un segreto |
| --- | --- |
| macOS | Una password generica del portachiavi di login: `kSecAttrService` è il servizio, `kSecAttrAccount` l'account |
| iOS, tvOS, watchOS | Una password generica del portachiavi, allo stesso modo |
| Windows | Una credenziale generica di Gestione credenziali il cui target è `service/account`, al massimo 2560 byte |
| Linux | Un elemento del Secret Service (GNOME Keyring, KWallet) con attributi `service` e `account`; non disponibile dove la sessione non ne esegue nessuno o questo non ha un portachiavi predefinito |
| Android | Cifrato con una chiave AES dell'Android Keystore, nei file privati dell'app, fuori dai backup; le letture ripiegano anche sui valori che `expo-secure-store` ha cifrato nelle sue `SharedPreferences` `SecureStore` |
| Miniprogrammi WeChat | Archiviazione cifrata dalla piattaforma (`wx.setStorage` / `wx.getStorage` con `encrypt: true`, libreria base 2.21.3+); non disponibile con librerie base precedenti |
| Web, altri miniprogrammi | Non disponibile (`core.ErrSecretsUnavailable`): i browser non hanno un archivio di segreti lato client protetto dal sistema operativo (conserva le sessioni web in cookie `HttpOnly` impostati dal server), e i miniprogrammi QQ, Alipay e Douyin non dispongono di archiviazione cifrata |

Arrivi da un altro framework? Imposta `Service`, e `AccessGroup` su Apple, per leggere le voci che ha scritto:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

I test conservano i segreti in memoria, in `app.Secrets`.
