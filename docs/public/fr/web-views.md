---
title: Vues web, vidéo et caméra
description: Afficher des pages web, lire des vidéos et prévisualiser la caméra dans l'application.
group: Concepts clés
order: 25
---

## Vues web

`core.WebView` affiche une page web ou du HTML.

```go
core.WebView{Source: core.WebSource{Src: "https://nsgo.dev"}, Style: core.Style{FlexGrow: 1}}
```

- Attachez un `core.Ref` pour appeler `Load`, `Reload`, `GoBack`, `GoForward` et `Evaluate`.
- `OnNavigationStateChange` rapporte l'URL, le titre et l'historique.
- `UserAgent` remplace l'agent utilisateur ; `UserAgentSuffix` y ajoute.
- `InjectedJavaScriptBeforeContent` exécute un script avant ceux de la page.
- Une vue placée sous `DisplayNone` dès sa première image n'est pas créée et ne charge rien avant son premier affichage : les onglets jamais ouverts ne coûtent aucun processus web. Appelez `Reload` sur sa `Ref` pour charger la page plus tôt. Masquée ensuite, elle continue de tourner. Sous Linux, la page attend toujours d'être affichée.
- `RunInBackground` laisse une page tourner pendant que sa vue est hors de vue, par exemple dans une fenêtre masquée, sur macOS 14 et iOS 17 ou ultérieurs. Sinon, WebKit suspend la page, minuteurs compris, quelques minutes après son dernier affichage, ou quelques secondes après son chargement si elle n'a jamais été affichée. Ses minuteurs ralentissent quand même, comme dans un onglet en arrière-plan du navigateur, et iOS suspend toujours l'app entière en arrière-plan. Windows, Linux, Android et le web ne suspendent pas une page parce qu'elle est hors de vue.

tvOS et les mini-programmes n'ont pas de vue web : `cx.Env().HasWebView()` y vaut false, et la vue signale une erreur via `OnError`. Affichez autre chose sur ces cibles.

### Autorisations et limites

- **Caméra et micro** : mettez `Media` à `core.WebCamera`, `core.WebMicrophone` ou les deux, et déclarez les autorisations dans `nsgo.yaml` ([autorisations](permissions.md)). Sur le web, seule une page d’un autre site peut capturer, pas du HTML, qui se charge sans origine.
- **Verrouillage du pointeur** : sous macOS, Windows, Linux et sur le Web, une page peut verrouiller le pointeur après un clic, comme dans un navigateur, pour un jeu ou une visionneuse 3D, et Échap le libère. Les builds pour le Mac App Store (`nsgo build -channel store`) et iOS le refusent : WebKit ne l'autorise que par une API privée, qu'App Review peut rejeter. La vue web d'Android le refuse aussi.
- **Ce qu'une page peut charger** : `Subresources` restreint scripts, images et requêtes, comme `&core.WebSubresources{Schemes: []string{"data"}}` pour du HTML que vous n'avez pas écrit.
- **Où une page peut aller** : `AllowNavigation` limite une vue à des hôtes comme `[]string{"example.com", "*.example.com"}` : sa source, `Ref.Load` et les pages vers lesquelles elle navigue au niveau supérieur. Dans une portée avec `Access`, il restreint les hôtes que la portée accorde sans jamais les élargir ; une liste vide refuse toute page web. Le HTML perd une URL de base que la liste exclut, et là où `WebViewCapabilities().FilterNavigation` vaut false (le web), une source URL échoue de façon fermée avec `core.ErrWebRestrictionUnsupported`, sauf si la liste est `"*"`.
- **Popups** : `OnOpenWindow` reçoit les demandes de nouvelle fenêtre ; ouvrez l'URL vous-même ou ignorez-la.
- **Plein écran** : une page, ou un cadre avec `allow="fullscreen"`, peut afficher un élément en plein écran comme dans un navigateur, et `OnFullScreenChange` signale à l'app le début et la fin. macOS et iOS affichent l'élément dans une fenêtre à part. Sous Windows et Linux, la fenêtre de l'app passe en plein écran mais l'élément ne remplit que la vue ; faites donc remplir la fenêtre par la vue jusqu'à la fin. Sous Android, l'élément couvre la fenêtre de l'activité, barres système masquées, et Retour ou le masquage de la vue y met fin ; une app qui intègre la vôtre n'a besoin d'aucun code pour cela.
- **Téléchargements** : `OnDownload` enregistre les fichiers dans le dossier de données de l'application ; sans lui, ils sont annulés.
- **Son** : `Muted` coupe le son de la page.
- **Mise en page mobile** : `Mobile` affiche une page comme un téléphone, sur ordinateur.
- **Outils de développement** : sauf dans les builds de production de `nsgo build`, les outils de développement du moteur peuvent ouvrir une page : le menu Développement de Safari pour macOS 13.3 et iOS 16.4 ou ultérieur, Inspecter dans le menu contextuel de la page sous Windows et Linux, et `chrome://inspect` pour Android. Activez `Inspectable` pour l'autoriser aussi dans un build de production, par exemple pour des testeurs.

## Vidéo

`core.Video` lit un fichier ou une URL dans le lecteur de la plateforme.

```go
core.Video{Source: "https://video.example/clip.mp4", Controls: true}
```

- `Paused`, `Rate` et `Muted` contrôlent la lecture ; leurs formes `Func` suivent des signaux. `OnPlay` et `OnPause` rapportent les contrôles intégrés, gardez donc votre état synchronisé.
- `OnLoad` donne `VideoInfo`, par exemple si la vitesse peut changer.
- `Headers` envoie des en-têtes HTTP, comme `Referer`, sur Android, les plateformes Apple et Linux.
- `AudioSource` joue le son d'un fichier séparé sur les plateformes Apple.
- La vidéo transparente fonctionne avec HEVC alpha sur les plateformes Apple, WebM VP9 alpha sur Linux et les navigateurs compatibles. Là où l'alpha ne peut être gardé, `OnError` reçoit une `*core.MediaError` avec `core.MediaErrorAlphaUnsupported`.

Sur Linux, la vidéo demande les plug-ins GStreamer, dont `scaletempo` pour changer la vitesse et `souphttpsrc` pour HTTP.

## Aperçu caméra

`core.CameraPreview` affiche la caméra en direct dans votre mise en page, sur macOS.

```go
core.CameraPreview{
    Mirrored: true,
    Style:    core.Style{Width: core.Pt(160), Height: core.Pt(160), CornerRadius: 80},
    OnError:  func(err error) { log.Print(err) },
}
```

- `Device` choisit l'une des `cx.Env().Cameras()` ; vide signifie la caméra par défaut.
- Elle demande l'autorisation caméra la première fois, ce qui requiert `NSCameraUsageDescription` dans `apple.info`. Un refus arrive à `OnError` avec `core.CodeDenied`.
- `cx.Env().CanPreviewCamera()` dit si la plateforme le prend en charge.
