---
title: Yayınlama ve güncellemeler
description: GitHub ve itch.io'da yayınlayın, uygulamaların kanallar ve aşamalı dağıtımlarla kendini güncellemesini sağlayın.
group: Derleme ve yayınlama
order: 86
---

## GitHub'da yayınlamak

Bir masaüstü derlemesi `dist/releases` içine, `release.github`'daki GitHub deposundan veya `origin` Git uzağından kuran `install.sh` ve `install.ps1` yazar. Sürümün dosyalarını yükleyin:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Kullanıcılar sonra derlemenin yazdırdığı tek bir satırla kurar veya günceller:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Betikler sağlama toplamlarını denetler, ardından disk görüntüsünü, Linux paket yöneticisini veya sessiz Windows yükleyicisini kullanır. `HELLO_VERSION=1.1.0` (uygulamanızın adı büyük harflerle) bir sürüm seçer. Betikler `build.targets` içindeki tüm masaüstü sistemlerini kapsar; birkaç makine `-target` ile bunların birer bölümünü derliyorsa herhangi birinin betiklerini yüklemek yeterlidir.

## itch.io'da yayınlamak

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

`BUTLER_API_KEY` ayarlıyken derleyin ve yükleyin:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

İlk web yüklemesinden sonra itch.io'da oyun türünü HTML olarak ayarlayın ([Butler](https://itch.io/docs/butler/pushing.html)).

## Güncellemeler

`updates`, uygulamanın her platformun kendi yoluyla kendini güncellemesini sağlar:

```yaml
updates:
  key: zE0hx2FZwwHy6X7LbEP3GjTTE3KWfCAp5gsaBysC+vg=  # the public key nsgo keygen prints
  # channel: store                    # direct, store, steam or none; direct by default with a key, none without
  # feed: https://example.com/hello/  # where the release manifest and installers are; by default the latest GitHub release
  # mirrors: [https://mirror.example/]  # tried before the feed on Linux, Windows, macOS and Android
  # automatic: false                  # check only when asked; true by default
  # automatic_downloads: true          # download updates on their own; false by default
  # legacy_appcasts: false            # stop writing the appcasts apps built with NSGo 0.6 update through; true by default
```

1. `nsgo keygen` (ya da kuantum sonrası ML-DSA-65 ve Ed25519 anahtar çifti için `nsgo keygen -hybrid`) çalıştırın. Ortak anahtarı `updates.key` olarak commit'leyin; gizli olanı, sürümlerin derlendiği yerde, örneğin bir CI gizlisi olarak `NSGO_UPDATES_KEY` içinde tutun.
2. `NSGO_UPDATES_KEY` ayarlandığında her doğrudan derleme yükleyicilerini imzalar ve tüm hedeflerin paketlerini listeleyen ve bütün olarak imzalanan `nsgo-update.yaml` bildirimini yazar; Linux, Windows, macOS ve Android bunu okur. Ayrıca NSGo 0.6 ile derlenen kopyaların güncellendiği akış olan `appcast-<target>.xml` dosyasını yazar; kullanıcılarınız geçiş yaptığında `legacy_appcasts: false` ayarlayın. Onları yükleyicilerle birlikte yükleyin. Yükleyici veya APK değiştirildiğinde bu hedefin eski akışları ve sağlama toplamları silinir. Windows kanalları aynı kurulum dosyasını kullandığından her kanal için ayrı bir çıktı dizini kullanın.
3. `-release-notes notes.md`, güncelleme isteminin gösterdiği [sürüm notlarını](#sürüm-notları) ekler.

| Platform | Nasıl güncellenir |
| --- | --- |
| macOS | Uygulama yeni disk görüntüsünü indirip doğrular, içindeki uygulamanın aynı ekip tarafından imzalandığını denetler ve çıkarken kendini değiştirir; uygulama menüsüne Güncellemeleri Denetle… eklenir. Yazma izni olmayan bir klasördeki gibi değiştirilemeyen bir uygulama sürümün sayfasını açar |
| Windows | Uygulama yeni kurulumu indirip doğrular ve yeniden başlarken sessizce çalıştırır; taşınabilir kopya kendi çalıştırılabilir dosyasını değiştirir |
| Linux, Android | Uygulama paketi indirir ve doğrular, sonra kullanıcının onayıyla kurar |
| iOS | App Store günceller |
| Web | `updater.Check` yeni bir sürümü yeniden yüklemeyi önerir |

### Doğrudan dağıtımı denetleme

Akışları birleştirmeden veya dosyaları yüklemeden önce tek bir `direct` sürümünü çevrimdışı denetleyin. Komut, yükleyici imzalarını `updates.key` ile doğrular, URL’leri ve SHA-256 sağlama toplamlarını denetler. `nsgo-update.yaml` imzasını ve her paketin boyutunu da doğrular. Dosya veya imza eksikse denetim başarısız olur.

`-json` ile seçenekler veya proje ayarları geçersiz olsa bile standart çıktıya `passed: false` ve `errors` içeren bir rapor yazılır.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

`nsgo build` için belirttiğiniz değerleri kullanın. Ayarladıysanız `-name`, `-id`, `-output` ve `-release-channel` değerlerini de aktarın. Varsayılan olarak `build.targets` içinde appcast üreten hedefler denetlenir. `-target` ile belirtilen her hedef, aynı komutta sistemi `-skip-installers` ile hariç tutulmadıkça zorunludur. Atlanan hedefler `skipped` alanında listelenir. Hedef kalmazsa denetim başarısız olur. `-previous-build` ile derleme numarasının, numara yoksa sürümün artması gerekir.

Aralığı doğrulamak için derlemedeki `-phased-rollout` değerini kullanın. `-phased-rollout 0` sürümün hemen herkese sunulmasını gerektirir. `-manifest feed/nsgo-update.yaml`, sürümü kendi manifestinde değil bir [akışın](#birden-çok-yayın-kanalının-akışları) içinde denetler.

### Başka yerde derlenen paketleri imzalama

`nsgo sign updates`, Nix derlemesi gibi `nsgo build` dışında üretilen paketler için `nsgo-update.yaml` yazar ve `NSGO_UPDATES_KEY` içindeki anahtarlarla imzalar:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Paketleri bildirimin klasöründe tutun: onları göreli yollarla listeler, böylece klasörün bir yansısı her şeyi sunar.
- Her paketin türü dosya adından anlaşılır; anlaşılmazsa hedeften sonra yazın: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` ya da `apk`.
- `-o` konumunda zaten bulunan bildirim temel alınır: belirtilen hedef paketlerini değiştirir, argüman olarak verilen başka bir bildirim kendi hedeflerini ekler; farklı hedefleri derleyen makineler bunu gerektirir.
- `-patch-from previous/nsgo-update.yaml`, paketlerinin yanında duran önceki bir sürümün bildirimini belirtir: her AppImage, taşınabilir yürütülebilir dosya ve APK için o sürümün paketinden bir yamayı yenisinin yanına yazar (`PAKET.from-SÜRÜM.patch`) ve listeler. Yamaları paketlerle birlikte yükleyin: o paketten kurulan kopya yalnızca yamayı, diğer kopyalar paketin tamamını indirir.
- `NSGO_UPDATES_KEY` boşluklarla ayrılmış birden çok gizli anahtar içerebilir ve her biri imzalar. Komutu başka bir anahtarla yeniden çalıştırmak onun imzasını ekler; anahtar değiştirmek ya da hibrit bir anahtara geçmek için kullanılır.

### Birden çok yayın kanalının akışları

Yayın kanalları yapı taşlarıdır: NSGo varsayılan akış dışında hiçbir kanala ad vermez ve nerede barındırılacaklarına karar vermez. `nsgo sign feed`, sürüm manifestlerini her kanalın en yeni sürümünü listeleyen tek bir imzalı akışta birleştirir; böylece her barındırıcıda tüm kanallar için tek bir akış ya da kanal başına bir akış tutabilirsiniz:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Aynı kanal ve derleme numarasına sahip bir sürüm, akıştakinin yerini alır. Her kanal en yeni sürümünü, ya da `-keep N` kadarını, tutar ve eskilerini bırakır. Kullanıcılara yalnızca en yenisi sunulur.
- `-o` konumunda zaten bulunan bir akış temel alınır. Her manifest, sonucu da imzalayan `NSGO_UPDATES_KEY` içindeki bir anahtarla imzalanmış olmalıdır.
- `MANIFEST=URL`, o manifestin nereden sunulduğunu belirtir; böylece paketleri akışın yanında değilse oradan indirilir.

Linux, Windows, macOS ve Android, `updates.feed` altındaki `nsgo-update.yaml` akışını okur ve kullanıcının kanalındaki ya da varsayılan akıştaki en yeni sürümü alır. Hangi kanalların olduğunu ve hangisinin hangisini kapsadığını uygulama [yapılandırır](#çalışırken-yapılandırmak).

GitHub’da olası bir düzen, örnek olarak: akışı `releases/latest/download/` tarafından sunulan en son kararlı sürümün yanında tutun ve ön sürüm paketlerine mutlak URL ile başvurun.

```sh
# Ön sürüm olarak yayımlanan bir beta: en son kararlı sürümün akışına ekleyin.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Kararlı bir sürüm: yüklemeden önce önceki akışı yeni sürümün manifestine taşıyın.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Sürüm notları

Sürüm notları Markdown'dır. Kendi notu olmayan her dilin gösterdiği varsayılan notları verin, ardından her çeviriyi [dil etiketiyle](../localization.md), örneğin `zh-Hans`, verin:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- 4 KB'a kadar notlar `nsgo-update.yaml` içinde kalır. Daha uzun olanlar yanındaki `nsgo-update-notes-<sürüm>.<dil>.md` dosyasına gider ve imzalı manifest onu sabitler: onunla birlikte yükleyin. Her dilin notları 64 KB'a kadar olabilir.
- `nsgo sign updates` aynı `-release-notes` seçeneğini alır.
- Önceki sürümleri tutan bir akış (`nsgo sign feed -keep N`) onların notlarını da tutar; böylece birkaç sürüm geride olan bir kullanıcı her birinde neyin değiştiğini görür.
- Güncelleme istemi, kullanıcının sürümünden bu yana her sürümün notlarını, uygulamanın gösterdiği dilde düz metin olarak gösterir.

### Yayın kanalları ve aşamalı dağıtımlar

- `-release-channel beta`, bir sürümü yalnızca `updater.SetChannel(cx, "beta")` ile katılan kullanıcılara sunar. Kanalların öğelerini birleştiren bir `feed` tutun.
- `-phased-rollout 24h` her gün kullanıcıların yedide birine daha ulaşır; elle yapılan bir denetim onu hemen alır.

### Yansılar

Linux, Windows, macOS ve Android, `nsgo-update.yaml` dosyasını ve paketlerini önce `updates.mirrors` üzerinden, sonra akışın kendisinden okur; her yansı tam URL'nin önüne konan bir https önekidir, örneğin `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`.

- Son seferde çalışan kaynak önce denenir. Bir denetim süresini kaynaklar arasında paylaştırır ve birinde duran indirme sonrakinden devam eder.
- Neyin kurulacağına bildirimin imzası ve her paketin SHA-256'sı karar verir; bu yüzden bir yansı başarısız olabilir ama bir güncellemeyi değiştiremez. Uygulamanın kabul ettiğinden eski bir bildirim reddedilir.
- `updater.SetMirrors(cx, list)` listeyi değiştirir, örneğin kullanıcının seçtiği kaynaklarla; `nil`, `nsgo.yaml` dosyasındakini geri getirir. `updater.Mirrors(cx)` listeyi bildirir.
- `github.com/nsgo-dev/nsgo/updater/updatehttp` paketindeki `updatehttp.Use(client)`, bu istekleri uygulamanın kendi `*http.Client` istemcisiyle, örneğin kullanıcının proxy'sini kullananla gönderir. Uygulama yalnızca o zaman `net/http` bağlar.

### Kanallar

Kanal, uygulamayı kimin güncelleyeceğine karar verir. `-channel`, `updates.channel`'ın yerine geçer:

| Kanal | Kimin için | Güncellemeler |
| --- | --- | --- |
| `direct` | GitHub, web siteniz, Homebrew ve winget | Uygulama kendini günceller |
| `store` | Uygulama mağazaları ve Flathub | Mağaza günceller ([mağaza paketleri](stores.md)) |
| `steam` | Steam | Steam günceller ([depolar](stores.md#steam-depoları)) |
| `none` | Linux dağıtımları ve yeniden paketleyiciler | Hiçbir şey |

Doğrudan bir derlemeyi asla bir mağazaya yüklemeyin. Doğrudan sürümler ayrıca `dist/releases` içine bir Homebrew cask'ı ve bir winget manifesti yazar. Bir mağaza, Flatpak, Nix, Scoop veya TestFlight tarafından kurulan bir uygulama güncellemeleri ona bırakır.

### Linux kopyaları

Linux'ta uygulama açılırken kopyasının nereden geldiğine bakar ve varsayılan olarak yalnızca NSGo'nun yayımladığını günceller:

| Kopya | Varsayılan |
| --- | --- |
| Kullanıcının yazabildiği bir klasördeki AppImage | Kendini değiştirir |
| `nsgo build`'in `direct` için yaptığı `.deb` veya Arch paketi | Sonrakini apt (yoksa dpkg) veya pacman ile kurar, parolayı soracak bir polkit aracısı yoksa sayfayı sunar |
| Hiçbir şeyin kurmadığı bir yürütülebilir dosya ya da salt okunur bir AppImage | Sürüm sayfasını önerir |
| Diğer her paket: bir dağıtımın, bir PPA'nın ya da AUR'un, rpm, Nix, Guix, Homebrew, Flatpak veya Snap | Kendi paket yöneticisine bırakır |

`nsgo build` direct paketlerini meta verilerinde işaretler (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`); sürümün dosyalarından yeniden derlenen bir pakette bu işaret olmaz, bu yüzden paketleyicilerin bir şey değiştirmesi gerekmez. Kendiniz karar vermek için `nsgo.Run`'dan önce bir politika ayarlayın:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // AUR derlemelerini de güncelle
	}
	return updater.DefaultPolicy(o)
}})
```

`ActionPackage`, `ActionReplace`, `ActionPage` veya `ActionNone` döndürür: paketi kurmak, AppImage'ı değiştirmek, sayfayı önermek ya da kopyaya dokunmamak.

### Windows kopyaları

Windows'ta kurulumun yüklediği klasördeki kopya, bir sonraki sürümün kurulumunu çalıştırır; kurulum, uygulamanın `OnQuitRequest` işleyicileri çıkmasına izin verince sessizce yükler ve uygulamayı yeniden açar. Biri iptal ederse uygulama çalışmaya devam eder ve kurulum, uygulama bir sonraki kapanışında yükler. `windows.portable: true`, kullanıcıların koydukları yerde çalıştırdığı tek başına çalıştırılabilir dosyayı da, `<name>-<version>-windows-<arch>.exe`, yayımlar:

| Kopya | Varsayılan olarak |
| --- | --- |
| Kullanıcının veya winget'in çalıştırdığı kurulumla yüklenen | Bir sonraki kurulumu çalıştırır |
| Kullanıcının yazabildiği bir klasördeki taşınabilir dosya | Kendini değiştirir, eskisini bir sonraki açılışa kadar `<name>.exe.old` olarak tutar |
| Kullanıcının yazamadığı bir klasördeki herhangi biri | Sürümün sayfasını sunar |
| Scoop veya bir MSIX paketiyle ya da winget tarafından taşınabilir paket olarak yüklenen | Güncellemeleri onlara bırakır |

Taşınabilir dosya lisans bildirimlerini kendi içinde taşır, bu yüzden paketinde başka bir şey olmamalıdır: kaynak, kitaplık, komut ya da `windows.command_line` olmaz. `updater.Origin` kurulumu `Manager: "setup"`, taşınabilir kopyayı `OriginPortable` olarak bildirir ve aynı `Policy` karar verir. NSGo'nun yazdığı manifest kurulumu çalıştırdıysa veya winget taşınabilir bir paket yüklediyse `Manager` `"winget"`, Scoop ve MSIX kopyalarında `"Scoop"` ve `"MSIX"` olur. macOS'ta bir Homebrew cask'ının yüklediği uygulama, `Manager: "Homebrew"` olan bir `OriginBundle`'dır ve cask `auto_updates true` belirttiği için diğerleri gibi kendini değiştirir.

### Uygulamadan denetlemek

- `updater.Check(cx)` menü öğesi gibi hemen denetler; `updater.CheckInBackground(cx)` yalnızca yeni bir şey varsa konuşur; `updater.CheckDaily(cx)` en fazla günde bir kez.
- `updater.Status(cx)`, Linux, Windows, macOS ve Android'deki indirme ilerlemesi dahil durumu izler.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` ve `updater.SetChannel` kullanıcının seçimlerini tutar.
- Otomatik indirmeler, `updates.automatic_downloads`, açıkken arka plandaki bir denetim yeni sürümü sormadan indirir: Linux, Windows ve macOS uygulama kapanırken kurar, Android ise indirildiğinde önerir.
- `updater.CapabilityOf(cx)`, ağ isteği yapmadan bu kopyanın nasıl güncellendiğini ve Linux, Windows ve macOS'ta nereden geldiğini (`Origin`) söyler.

Geliştirme derlemeleri asla güncellenmez.

### Kendi güncelleme arayüzünüz

`updater.Check` NSGo'nun uyarılarını gösterir. Kendinizinkini göstermek için aynı adımları kullanın:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// u.Version ile u.Releases notlarını gösterin: çalışan sürümden bu yana her sürüm.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // bu kopya onu kendisi kuramaz
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // ya da hemen yeniden başlatmak için updater.Install(cx, nil)
		}
	})
})
```

- `Find` için `true`, aşamalı dağıtımlar dahil otomatik denetimler gibi denetler. Kullanıcının NSGo penceresinde atladığı sürümü de bulur: `updater.Status(cx).Skipped` için bildirim göstermeyin.
- Her sürümün `Notes` alanı, uygulamanın gösterdiği dilde, yoksa varsayılan Markdown notlardır. Manifestin yanındaki bir dosyada tutulan notların `Markdown` alanı, `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` onları okuyana dek boştur. Onları `ui.TextView{Markdown: markdown}` ile gösterin.
- `updater.Status(cx)`, güncelleme hazır olana (`PhaseReady`) kadar indirmeyi (`Phase`, `Loaded`, `Total`) izler.
- `Install` hemen kurar ve yeniden başlatır. `InstallOnQuit` Linux, Windows ve macOS'ta uygulama kapanırken kurar; Android'in yükleyicisi kullanıcıya sorar, orada `Install` kullanın.

### Çalışırken yapılandırmak

`nsgo.Run` öncesinde `updater.Configure`, `nsgo build`'in `nsgo.yaml` içindeki `updates`'ten aldığını değiştirir; `go build` ya da Nix gibi başka yollarla derlenen veya başlarken karar veren uygulamalar içindir:

```go
updater.Configure(updater.Config{
	Version:  version, // derlemenizin ayarladığı gibi
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Ayarlanan her alan `nsgo.yaml`'dakinin yerini alır; boş alan onu korur. `Mirrors`, `Target` ve `Policy` de vardır.
- `nsgo build`'in yapmadığı bir derleme, bir akış adlandırdığında kendini günceller; `nsgo dev` hiç denetlemez.
- `Feeds` bir kanala kendi bildirimini verir, `Channels` ise bir kanalın başka hangi kanalları da aldığını söyler. Adı geçmeyen bir kanal kendi sürümlerini ve varsayılan akışınkileri alır.
- Linux, Windows, macOS ve Android okur.
