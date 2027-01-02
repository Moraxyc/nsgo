---
title: Dosyalar ve depolama
description: Dosya ve fotoğraf seçip kaydedin, paketlenmiş varlıkları okuyun, veri saklayın, bulut üzerinden eşitleyin ve gizli bilgileri tutun.
group: Platform özellikleri
order: 65
---

## Fotoğraflar ve dosyalar

`cx.PickImages` sistemin fotoğraf seçicisini gösterir:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` kamerayı açar; `cx.Env().CanTakePhoto` kamera olup olmadığını söyler.
- `cx.ScanCode` bir QR kodu veya barkodu tarar; metnini güvenilmez sayın. `NSCameraUsageDescription` ve Android'in `CAMERA` iznini gerektirir.
- `cx.PickFiles` dosya, `cx.PickDirectories` klasör seçer; `cx.SaveFile` bir kaydetme iletişim kutusu gösterir. `SaveOptions.Accept` yazmadan önce bir hedefi reddedebilir.
- `Multiple` ile `PickFiles`, `PickMedia` ve `PickDirectories`, siz bir `Limit` belirlemedikçe kullanıcının seçtiği her şeyi döndürür. `PickImages` her görüntüyü bellekte tutar, bu yüzden `Limit` başka bir şey söylemedikçe `core.MaxPicked` (100) sayısında durur. Çoğu sistem iletişim kutusu sınırdan fazlasını seçmeye izin verir: `OnOverLimit` o zaman, `done` ilklerini almadan önce kaç tane seçildiğini bildirir. Bazı sistemlerin seçicilerinin kendi sınırı vardır; örneğin HarmonyOS'ta 500, mini programlarda 100.
- `PickDirectoriesOptions.Persist`, bir klasöre erişimi açılışlar arasında korur: `Token`'ını kaydedin, sonra `cx.OpenDirectory` ile yeniden açın.
- `PickDirectoriesOptions.Write`, uygulamanın `Directory`'nin `Create`, `Mkdir`, `Rename` ve `Remove` yöntemleriyle klasöre yazmasını sağlar; klasörün `Path`'i olmayan Android'de de çalışır, ancak orada bunları uygulamanın goroutine'i dışında çağırın ve yalnızca aynı klasör içinde yeniden adlandırın. `Write` olmadan `fs.ErrPermission` ile başarısız olurlar ve web bir klasöre yazamaz.
- Android'de bir klasörde, buluttakilerin bazıları gibi, sağlayıcısının boyutunu bildirmediği dosyalar olabilir: bunların `fs.FileInfo`'sunun `Size()` değeri -1'dir, 0 ise yalnızca boş dosyada olur. Böyle bir dosyayı toplama katmayın veya ilerlemesini toplam olmadan gösterin.
- `cx.PickScreenColor` ekranın herhangi bir yerinden renk seçer.

Testler seçicileri sistem arayüzünün yerine `app.PickImages`, `app.PickFiles` ve benzerleriyle yanıtlar.

### Fotoğraf kaydetmek

`mobile.SavePhoto`, iOS ve Android'de fotoğraf arşivine bir görsel ekler. iOS `NSPhotoLibraryAddUsageDescription` gerektirir. Masaüstünde `cx.SaveFile` kullanın.

### Paketlenmiş varlıklar

`resources/` altındaki dosyalar uygulamayla dağıtılır. Birini `cx.ReadAsset("asset:maps/level.bin", done)` ile okuyun; eksik bir dosya `core.ErrAssetNotFound` verir.

Nokta ile başlayan dosyalar ve `*.pem` veya `credentials.json` gibi kimlik bilgisine benzeyen dosyalar paketlemede reddedilir. Güvenli bir dosyayı açıkça listeleyin:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Depolama

`cx.Storage()` dizeleri anahtara göre cihazda tutar:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Okumalar değişiklikleri izler. `SetItem`, bir değer depolamayı kotanın ötesine büyütecekse başarısız olur, varsayılan 5 MiB.
- `cx.DataDir()` ve `cx.CacheDir()` daha büyük dosyaları, `cx.LogsDir()` günlükleri tutar.
- Web'de depolama `localStorage`'dır; daha fazlası için [`web.storage: indexeddb`](web.md#web-depolama) ayarlayın.
- Depolama şifrelenmez: belirteçleri [gizli bilgilerde](#gizli-bilgiler) tutun.

### Kullanıcının klasörleri

`desktop.UserDir`, masaüstünde Belgeler, İndirilenler, Masaüstü, Resimler, Müzik veya Videolar klasörünü döndürür. Başka yerlerde başarısız olur ve uygulama bunun yerine bir seçiciyle sorar:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Çökme raporları

Yayın derlemeleri çökme izlerini tutar. `cx.CrashReports()` onları bir sonraki açılışta listeler; `Open()` birini okur, `Acknowledge()` siler.

## Disk alanı

`cx.DiskSpace` toplam ve kullanılabilir alanı bildirir. Apple derlemeleri `apple.privacy.accessed_apis` içinde bir neden bildirmelidir ([Apple'ın nedenleri](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Bulut depolama

`cloud` paketi küçük girdileri ve dosyaları cihazlar arasında; Apple platformlarında iCloud, Android'de Play Games Saved Games ile eşitler:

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

iCloud'u `nsgo.yaml`'da etkinleştirin; imzalama profili buna izin vermelidir:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Windows, Linux ve web'de olduğu gibi bir arka uç yoksa çağrılar `cloud.ErrUnavailable` döndürür. Steam'de Auto-Cloud, `cx.DataDir()`'ı kod olmadan eşitler.

## Gizli bilgiler

`cx.Secrets()` belirteçleri ve parolaları sistemin güvenli deposunda tutar. Çağrılar bekleyebilir, bu yüzden onları bir goroutine'de çalıştırın:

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

| Platform | Gizli bilginin tutulduğu yer |
| --- | --- |
| macOS | Oturum açma anahtar zincirinin genel bir parolası: `kSecAttrService` hizmet, `kSecAttrAccount` hesaptır |
| iOS, tvOS, watchOS | Anahtar zincirinin genel bir parolası, aynı şekilde |
| Windows | Hedefi `service/account` olan, en fazla 2560 baytlık bir Credential Manager genel kimlik bilgisi |
| Linux | `service` ve `account` özniteliklerine sahip bir Secret Service (GNOME Keyring, KWallet) öğesi; oturumun hiçbirini çalıştırmadığı ya da varsayılan bir anahtarlığın olmadığı yerde kullanılamaz |
| Android | Android Keystore'un bir AES anahtarıyla şifrelenmiş olarak, uygulamanın özel dosyalarında, yedeklerin dışında; okumalar ayrıca `expo-secure-store`'un kendi `SecureStore` `SharedPreferences`'ı içine şifrelediği değerlere de geri döner |
| WeChat mini programları | Platform tarafından şifrelenmiş depolama (`encrypt: true` ile `wx.setStorage` / `wx.getStorage`, temel kitaplık 2.21.3+); daha eski temel kitaplıklarda kullanılamaz |
| Web, diğer mini programlar | Kullanılamaz (`core.ErrSecretsUnavailable`): tarayıcıların işletim sistemi tarafından korunan bir istemci gizli bilgi deposu yoktur (web oturumlarını sunucunun ayarladığı `HttpOnly` çerezlerinde tutun) ve QQ, Alipay ile Douyin mini programlarında şifrelenmiş depolama yoktur |

Başka bir çerçeveden mi geçiyorsunuz? Onun yazdığı öğeleri okumak için `Service`'i, Apple'da ayrıca `AccessGroup`'u ayarlayın:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

Testler gizli bilgileri bellekte, `app.Secrets` içinde tutar.
