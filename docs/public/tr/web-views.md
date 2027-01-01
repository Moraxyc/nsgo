---
title: Web görünümleri, video ve kamera
description: Uygulamanın içinde web sayfaları gösterin, video oynatın ve kamerayı önizleyin.
group: Temel kavramlar
order: 25
---

## Web görünümleri

`core.WebView` bir web sayfası veya HTML gösterir.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- `Load`, `Reload`, `GoBack`, `GoForward` ve `Evaluate` çağırmak için bir `core.Ref` bağlayın.
- `OnNavigationStateChange` URL'yi, başlığı ve geçmişi bildirir.
- `UserAgent` kullanıcı aracısını değiştirir; `UserAgentSuffix` sonuna ekler.
- `InjectedJavaScriptBeforeContent`, sayfanın kendi betiklerinden önce bir betik çalıştırır.
- İlk kareden itibaren `DisplayNone` altında olan bir görünüm oluşturulmaz ve ilk kez gösterilene kadar hiçbir şey yüklemez; böylece hiç açılmayan sekmeler web süreci harcamaz. Sayfayı daha önce yüklemek için `Ref`'inde `Reload` çağırın. Sonradan gizlenirse çalışmaya devam eder. Linux'ta sayfa her zaman gösterilmeyi bekler.
- `RunInBackground`, macOS 14 ve iOS 17 veya sonrasında, görünümü gizli bir pencerede olduğu gibi gözden uzaktayken sayfayı çalışır tutar. Aksi hâlde WebKit sayfayı, zamanlayıcılarıyla birlikte, son gösterilmesinden dakikalar sonra, hiç gösterilmediyse yüklenmesinden saniyeler sonra askıya alır. Zamanlayıcıları yine de tarayıcının arka plan sekmesindeki gibi yavaşlar ve iOS arka planda uygulamanın tamamını askıya almayı sürdürür. Windows, Linux, Android ve web, sayfayı gözden uzak olduğu için askıya almaz.

tvOS ve mini programlarda web görünümü yoktur: orada `cx.Env().HasWebView()` false olur ve görünüm `OnError` ile bir hata bildirir. Bu hedeflerde başka bir şey gösterin.

### Yetkiler ve sınırlar

- **Kamera ve mikrofon**: `Media`'yı `core.WebCamera`, `core.WebMicrophone` veya ikisine ayarlayın ve izinleri `nsgo.yaml`'da bildirin ([izinler](permissions.md)). Web’de yalnızca başka bir sitenin sayfası yakalayabilir; kaynaksız yüklenen HTML yakalayamaz.
- **İşaretçi kilidi**: macOS, Windows, Linux ve web'de bir sayfa, oyun veya 3B görüntüleyici için tarayıcıdaki gibi bir tıklamadan sonra işaretçiyi kilitleyebilir; Escape serbest bırakır. Mac App Store derlemeleri (`nsgo build -channel store`) ve iOS bunu reddeder: WebKit buna yalnızca App Review'un reddedebileceği özel bir API ile izin verir. Android'in web görünümü de reddeder.
- **Sayfanın ne yükleyebileceği**: `Subresources` betikleri, görselleri ve istekleri kısıtlar; örneğin sizin yazmadığınız HTML için `&core.WebSubresources{Schemes: []string{"data"}}`.
- **Sayfanın nereye gidebileceği**: `AllowNavigation` bir görünümü `[]string{"example.com", "*.example.com"}` gibi ana bilgisayarlarla sınırlar: kaynağını, `Ref.Load` çağrısını ve üst düzeyde gittiği sayfaları. `Access` içeren bir kapsamda, kapsamın verdiği ana bilgisayarları daraltır, asla genişletmez; boş liste her web sayfasını reddeder. HTML, listenin dışarıda bıraktığı temel URL'yi kaybeder ve `WebViewCapabilities().FilterNavigation` değerinin false olduğu yerlerde (web), liste `"*"` olmadıkça URL kaynağı `core.ErrWebRestrictionUnsupported` ile güvenli biçimde başarısız olur.
- **Açılır pencereler**: `OnOpenWindow` yeni pencere isteklerini alır; URL'yi kendiniz açın veya yok sayın.
- **Tam ekran**: bir sayfa veya `allow="fullscreen"` içeren bir çerçeve, tarayıcıdaki gibi bir öğeyi tam ekran gösterebilir; `OnFullScreenChange` başlangıcı ve bitişi uygulamaya bildirir. macOS ve iOS öğeyi kendi penceresinde gösterir. Windows ve Linux'ta uygulamanın penceresi tam ekran olur, ancak öğe yalnızca görünümü doldurur; bu yüzden bitene kadar görünümün pencereyi doldurmasını sağlayın. Android'de öğe, sistem çubukları gizliyken activity'nin penceresini kaplar; Geri veya görünümü gizlemek bunu bitirir. Uygulamanızı gömen uygulamanın bunun için koda ihtiyacı yoktur.
- **İndirmeler**: `OnDownload` dosyaları uygulamanın veri klasörüne kaydeder; o olmadan indirmeler iptal edilir.
- **Ses**: `Muted` sayfayı sessize alır.
- **Telefon yerleşimi**: `Mobile`, masaüstünde bir sayfayı telefonda göründüğü gibi gösterir.
- **Geliştirici araçları**: `nsgo build` sürüm derlemeleri dışında, motorun geliştirici araçları bir sayfayı açabilir: macOS 13.3 ve iOS 16.4 veya sonrası için Safari'nin Geliştir menüsü, Windows ve Linux'ta sayfanın bağlam menüsündeki İncele, Android için `chrome://inspect`. Örneğin test kullanıcıları için bir sürüm derlemesinde de izin vermek üzere `Inspectable`'ı ayarlayın.

## Video

`core.Video`, bir dosyayı veya URL'yi platformun oynatıcısında oynatır.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate` ve `Muted` oynatmayı denetler; `Func` biçimleri sinyalleri izler. `OnPlay` ve `OnPause` yerleşik denetimleri bildirir, bu yüzden durumunuzu senkron tutun.
- `OnLoad`, hızın değiştirilip değiştirilemeyeceği gibi bilgileri içeren `VideoInfo` verir.
- `Headers`, Android, Apple platformları ve Linux'ta `Referer` gibi HTTP başlıkları gönderir.
- `AudioSource`, Apple platformlarında sesi ayrı bir dosyadan çalar.
- Saydam video, Apple platformlarında HEVC alfa, Linux'ta ve destekleyen tarayıcılarda VP9 alfa WebM ile çalışır. Alfanın korunamadığı yerde `OnError`, `core.MediaErrorAlphaUnsupported` içeren bir `*core.MediaError` alır.

Linux'ta video, hız değişikliği için `scaletempo` ve HTTP için `souphttpsrc` dahil GStreamer eklentilerini gerektirir.

## Kamera önizlemesi

`core.CameraPreview`, macOS'ta canlı kamerayı yerleşiminizin içinde gösterir.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device`, `cx.Env().Cameras()` içinden birini seçer; boş, varsayılan kamera demektir.
- İlk seferde kamera izni ister; bu, `apple.info` içinde `NSCameraUsageDescription` gerektirir. Reddedilirse `OnError`'a `core.CodeDenied` ulaşır.
- `cx.Env().CanPreviewCamera()` platformun bunu destekleyip desteklemediğini söyler.
