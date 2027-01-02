---
title: Fichiers et stockage
description: Choisir et enregistrer des fichiers et photos, lire les ressources embarquées, stocker des données, synchroniser via le cloud et garder des secrets.
group: Fonctionnalités plateforme
order: 65
---

## Photos et fichiers

`cx.PickImages` affiche le sélecteur de photos du système :

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` ouvre la caméra ; `cx.Env().CanTakePhoto` dit s'il y en a une.
- `cx.ScanCode` scanne un QR code ou un code-barres ; traitez son texte comme non fiable. Il demande `NSCameraUsageDescription` et l'autorisation `CAMERA` d'Android.
- `cx.PickFiles` choisit des fichiers, `cx.PickDirectories` des dossiers, et `cx.SaveFile` affiche un dialogue d'enregistrement. `SaveOptions.Accept` peut refuser une destination avant l'écriture.
- Avec `Multiple`, `PickFiles`, `PickMedia` et `PickDirectories` renvoient tout ce que l'utilisateur a choisi, sauf si vous fixez un `Limit`. `PickImages` garde chaque image en mémoire et s'arrête donc à `core.MaxPicked` (100), sauf si `Limit` en décide autrement. La plupart des dialogues système laissent choisir au-delà de la limite : `OnOverLimit` vous indique alors combien ont été choisis, avant que `done` reçoive les premiers. Les sélecteurs de certains systèmes ont leur propre limite, comme 500 sur HarmonyOS et 100 dans les mini-programmes.
- `PickDirectoriesOptions.Persist` garde l'accès à un dossier entre les lancements : enregistrez son `Token`, puis rouvrez-le avec `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` permet à l'app d'écrire dans le dossier avec `Create`, `Mkdir`, `Rename` et `Remove` du `Directory`, y compris sur Android, où le dossier n'a pas de `Path` ; là, appelez-les hors de la goroutine de l'app et ne renommez qu'à l'intérieur d'un même dossier. Sans `Write`, elles échouent avec `fs.ErrPermission`, et le web ne peut pas écrire dans un dossier.
- Sur Android, un dossier peut contenir des fichiers dont le fournisseur n'indique pas la taille, comme certains dans le cloud : `Size()` de leur `fs.FileInfo` vaut -1, et 0 seulement pour un fichier vide. Laissez un tel fichier hors d'un total, ou affichez sa progression sans total.
- `cx.PickScreenColor` choisit une couleur n'importe où à l'écran.

Les tests répondent aux sélecteurs à la place de l'interface système, via `app.PickImages`, `app.PickFiles` et similaires.

### Enregistrer des photos

`mobile.SavePhoto` ajoute une image à la photothèque sur iOS et Android. iOS demande `NSPhotoLibraryAddUsageDescription`. Sur ordinateur, utilisez `cx.SaveFile`.

### Ressources embarquées

Les fichiers sous `resources/` sont livrés avec l'application. Lisez-en un avec `cx.ReadAsset("asset:maps/level.bin", done)` ; un fichier manquant donne `core.ErrAssetNotFound`.

Les fichiers cachés et ceux qui ressemblent à des identifiants, comme `*.pem` ou `credentials.json`, sont refusés à l'empaquetage. Listez explicitement un fichier sûr :

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Stockage

`cx.Storage()` garde des chaînes par clé, sur l'appareil :

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Les lectures suivent les changements. `SetItem` échoue quand une valeur ferait dépasser le quota au stockage, 5 Mio par défaut.
- `cx.DataDir()` et `cx.CacheDir()` contiennent les fichiers plus gros ; `cx.LogsDir()` les journaux.
- Sur le web, le stockage est `localStorage` ; fixez [`web.storage: indexeddb`](web.md#stockage-web) pour plus.
- Le stockage n'est pas chiffré : gardez les jetons dans les [secrets](#secrets).

### Les dossiers de l'utilisateur

`desktop.UserDir` renvoie le dossier Documents, Téléchargements, Bureau, Images, Musique ou Vidéos sur ordinateur. Ailleurs il échoue, et l'application demande plutôt avec un sélecteur :

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Rapports de plantage

Les versions publiées gardent les traces de plantage. `cx.CrashReports()` les liste au lancement suivant ; `Open()` en lit un et `Acknowledge()` le supprime.

## Espace disque

`cx.DiskSpace` rapporte l'espace total et disponible. Les compilations Apple doivent déclarer une raison dans `apple.privacy.accessed_apis` ([raisons d'Apple](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Stockage cloud

Le package `cloud` synchronise de petites entrées et des fichiers entre appareils, avec iCloud sur les plateformes Apple et Play Games Saved Games sur Android :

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

Activez iCloud dans `nsgo.yaml` ; le profil de signature doit l'autoriser :

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Sans backend, comme sur Windows, Linux et le web, les appels renvoient `cloud.ErrUnavailable`. Sur Steam, Auto-Cloud synchronise `cx.DataDir()` sans code.

## Secrets

`cx.Secrets()` garde jetons et mots de passe dans le stockage sécurisé du système. Les appels peuvent attendre, exécutez-les donc sur une goroutine :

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

| Plateforme | Où un secret est conservé |
| --- | --- |
| macOS | Un mot de passe générique du trousseau de session : `kSecAttrService` est le service, `kSecAttrAccount` le compte |
| iOS, tvOS, watchOS | Un mot de passe générique du trousseau, de la même manière |
| Windows | Un identifiant générique du Gestionnaire d’identification dont la cible est `service/account`, 2560 octets au plus |
| Linux | Un élément du Secret Service (GNOME Keyring, KWallet) avec les attributs `service` et `account` ; indisponible lorsque la session n’en exécute aucun ou qu’il n’a pas de trousseau par défaut |
| Android | Chiffré avec une clé AES de l’Android Keystore, dans les fichiers privés de l’application, hors des sauvegardes ; les lectures se rabattent aussi sur les valeurs qu’`expo-secure-store` a chiffrées dans ses `SharedPreferences` `SecureStore` |
| Mini-programmes WeChat | Stockage chiffré par la plateforme (`wx.setStorage` / `wx.getStorage` avec `encrypt: true`, bibliothèque de base 2.21.3+) ; indisponible avec les bibliothèques de base plus anciennes |
| Web, autres mini-programmes | Indisponible (`core.ErrSecretsUnavailable`) : les navigateurs n’ont pas de magasin de secrets client protégé par le système d’exploitation (conservez les sessions web dans des cookies `HttpOnly` définis par le serveur), et les mini-programmes QQ, Alipay et Douyin n’ont pas de stockage chiffré |

Vous venez d'un autre framework ? Fixez `Service`, et `AccessGroup` sur Apple, pour lire les éléments qu'il a écrits :

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

Les tests gardent les secrets en mémoire, dans `app.Secrets`.
