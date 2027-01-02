---
title: File dan penyimpanan
description: Pilih dan simpan file dan foto, baca aset bawaan, simpan data, sinkronkan lewat cloud, dan simpan rahasia.
group: Fitur platform
order: 65
---

## Foto dan file

`cx.PickImages` menampilkan pemilih foto sistem:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` membuka kamera; `cx.Env().CanTakePhoto` memberi tahu apakah ada kamera.
- `cx.ScanCode` memindai kode QR atau barcode; anggap teksnya tidak tepercaya. Ia butuh `NSCameraUsageDescription` dan izin `CAMERA` Android.
- `cx.PickFiles` memilih file, `cx.PickDirectories` memilih folder, dan `cx.SaveFile` menampilkan dialog simpan. `SaveOptions.Accept` bisa menolak tujuan sebelum menulis.
- Dengan `Multiple`, `PickFiles`, `PickMedia`, dan `PickDirectories` mengembalikan semua yang dipilih pengguna kecuali Anda menetapkan `Limit`. `PickImages` menyimpan setiap gambar di memori, jadi berhenti di `core.MaxPicked` (100) kecuali `Limit` menentukan lain. Kebanyakan dialog sistem membolehkan pengguna memilih lebih dari batas: `OnOverLimit` lalu memberi tahu berapa yang dipilih, sebelum `done` menerima yang pertama. Pemilih beberapa sistem punya batas sendiri, seperti 500 di HarmonyOS dan 100 di mini program.
- `PickDirectoriesOptions.Persist` mempertahankan akses ke folder antar-peluncuran: simpan `Token`-nya, lalu buka lagi dengan `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` memungkinkan aplikasi menulis ke folder dengan `Create`, `Mkdir`, `Rename`, dan `Remove` milik `Directory`, juga di Android, tempat folder tidak punya `Path`; di sana, panggil di luar goroutine aplikasi dan ganti nama hanya di dalam satu folder. Tanpa `Write` semuanya gagal dengan `fs.ErrPermission`, dan web tidak bisa menulis ke folder.
- Di Android, folder bisa berisi file yang ukurannya tidak disebutkan penyedianya, misalnya sebagian file di cloud: `Size()` dari `fs.FileInfo`-nya adalah -1, dan 0 hanya untuk file kosong. Jangan hitung file seperti itu dalam total, atau tampilkan progresnya tanpa total.
- `cx.PickScreenColor` mengambil warna dari mana pun di layar.

Tes menjawab pemilih menggantikan antarmuka sistem, lewat `app.PickImages`, `app.PickFiles`, dan sejenisnya.

### Menyimpan foto

`mobile.SavePhoto` menambahkan gambar ke pustaka foto di iOS dan Android. iOS butuh `NSPhotoLibraryAddUsageDescription`. Di desktop, gunakan `cx.SaveFile`.

### Aset bawaan

File di `resources/` ikut dikirim bersama aplikasi. Baca satu dengan `cx.ReadAsset("asset:maps/level.bin", done)`; file yang tidak ada memberi `core.ErrAssetNotFound`.

Dotfile dan file yang tampak seperti kredensial, seperti `*.pem` atau `credentials.json`, ditolak saat pengemasan. Sebutkan file yang aman secara eksplisit:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Penyimpanan

`cx.Storage()` menyimpan string per kunci, di perangkat:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Pembacaan mengikuti perubahan. `SetItem` gagal saat sebuah nilai akan membuat penyimpanan tumbuh melewati kuota, bawaan 5 MiB.
- `cx.DataDir()` dan `cx.CacheDir()` menampung file lebih besar; `cx.LogsDir()` menampung log.
- Di web, penyimpanan adalah `localStorage`; atur [`web.storage: indexeddb`](web.md#penyimpanan-web) untuk lebih besar.
- Penyimpanan tidak dienkripsi: simpan token di [rahasia](#rahasia).

### Folder pengguna

`desktop.UserDir` mengembalikan folder Documents, Downloads, Desktop, Pictures, Music, atau Videos di desktop. Di tempat lain ia gagal, dan aplikasi bertanya lewat pemilih:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Laporan crash

Build rilis menyimpan trace crash. `cx.CrashReports()` mendaftarnya di peluncuran berikutnya; `Open()` membaca satu dan `Acknowledge()` menghapusnya.

## Ruang disk

`cx.DiskSpace` melaporkan ruang total dan tersedia. Build Apple harus mendeklarasikan alasan di `apple.privacy.accessed_apis` ([alasan dari Apple](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Penyimpanan cloud

Paket `cloud` menyinkronkan entri kecil dan file antar-perangkat, dengan iCloud di platform Apple dan Play Games Saved Games di Android:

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

Aktifkan iCloud di `nsgo.yaml`; profil penandatanganan harus mengizinkannya:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Tanpa backend, seperti di Windows, Linux, dan web, panggilan mengembalikan `cloud.ErrUnavailable`. Di Steam, Auto-Cloud menyinkronkan `cx.DataDir()` tanpa kode.

## Rahasia

`cx.Secrets()` menyimpan token dan kata sandi di penyimpanan aman sistem. Panggilan bisa menunggu, jadi jalankan di goroutine:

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

| Platform | Tempat rahasia disimpan |
| --- | --- |
| macOS | Kata sandi generik di keychain login: `kSecAttrService` adalah layanannya, `kSecAttrAccount` adalah akunnya |
| iOS, tvOS, watchOS | Kata sandi generik di keychain, dengan cara yang sama |
| Windows | Kredensial generik di Credential Manager yang targetnya `service/account`, paling banyak 2560 byte |
| Linux | Item di Secret Service (GNOME Keyring, KWallet) dengan atribut `service` dan `account`; tidak tersedia jika sesi tidak menjalankan layanan tersebut atau layanan itu tidak memiliki keyring bawaan |
| Android | Dienkripsi dengan kunci AES dari Android Keystore, di file privat aplikasi, di luar cadangan; pembacaan juga beralih ke nilai yang dienkripsi `expo-secure-store` ke dalam `SharedPreferences` `SecureStore` miliknya |
| Mini program WeChat | Penyimpanan terenkripsi platform (`wx.setStorage` / `wx.getStorage` dengan `encrypt: true`, pustaka dasar 2.21.3+); tidak tersedia di pustaka dasar yang lebih lama |
| Web, mini program lain | Tidak tersedia (`core.ErrSecretsUnavailable`): peramban tidak memiliki penyimpanan rahasia klien yang dilindungi OS (simpan sesi web di cookie `HttpOnly` yang diatur server), dan mini program QQ, Alipay, dan Douyin tidak memiliki penyimpanan terenkripsi |

Pindah dari framework lain? Atur `Service`, dan di Apple `AccessGroup`, untuk membaca item yang ditulisnya:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

Tes menyimpan rahasia di memori, di `app.Secrets`.
