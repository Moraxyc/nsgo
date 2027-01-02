---
title: Intégration au système
description: Lancer à l'ouverture de session, ouvrir documents et liens, recevoir des partages, prévisualiser des fichiers dans QuickLook et livrer des App Clips.
group: Compilation et publication
order: 82
---

## Lancer à l'ouverture de session

`desktop.SetLaunchAtLogin(cx, on)` démarre l'application à l'ouverture de session, et `desktop.LaunchAtLogin(cx, done)` lit le réglage. `desktop.LaunchedAtLogin(cx)` dit si ce lancement vient de l'ouverture de session, pour démarrer caché. Flatpak demande à l'utilisateur via un portail. Un Snap déclare lui-même le fichier de démarrage automatique :

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

Par défaut, un Flatpak ne peut pas lire le réglage : `desktop.LaunchAtLogin` renvoie la dernière réponse du portail pendant cette exécution et, après un redémarrage, false jusqu'à ce que l'application le définisse à nouveau. Pour lire l'état du système, même après un changement hors de l'application, ajoutez le dossier de démarrage automatique à `finish-args` dans votre copie de `flatpak/<id>.yml`, car chaque build réécrit ce fichier :

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

Le `.flatpak` écrit par `nsgo build` n'a pas cette autorisation. Son utilisateur peut l'accorder avec `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`.

## Types de fichiers

`file_types` enregistre les documents qu'ouvre l'application, sur macOS, Windows, Linux, iOS, Android et HarmonyOS :

```yaml
file_types:
  - name: Flow File
    extensions: [flow]
    # id: dev.example.hello.flow   # <id>.<first extension> by default; another's ID imports its type
    # icon: assets/Flow.icns       # macOS document icon; or a square PNG
    # role: viewer                 # editor by default
    # conforms: [public.json]      # public.data by default
    # mime: [application/json]     # existing MIME types; otherwise inferred on Linux
```

L'application les reçoit avec `desktop.OnOpenFiles`, même quand elle tourne déjà :

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- Sur Windows et Linux, les chemins de fichiers parmi les arguments de lancement s'ouvrent ; `nsgo.LaunchFiles(parse)` laisse une application en ligne de commande décider quels arguments sont des fichiers.
- iOS, Android et HarmonyOS copient les documents dans des fichiers temporaires ; déplacez-les dans `cx.DataDir()` pour les garder.
- Android choisit les applications par type de média, pas par extension : avec une extension propre, l'application est proposée pour tout fichier de type inconnu. Indiquez `platforms` sans `android` pour l'éviter.
- `desktop.AddRecentFile` ajoute à Ouvrir l'élément récent et à la Jump List.
- `desktop.SetDockMenu` fixe des actions sur l'icône de l'application dans le Dock ou la barre des tâches.
- `desktop.SetAppIcon` change l'icône de l'application en cours dans le Dock ou sur les boutons de la barre des tâches de ses fenêtres, et `nil` rétablit celle du paquet ; elle dure jusqu'à la fermeture, donc redéfinissez-la au lancement, et `desktop.CanSetAppIcon` vaut false sous Linux.

## Liens

`url_schemes` donne à l'application des liens comme `myapp://settings` :

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- Sur téléphone, utilisez `mobile.OnOpenLinks`.
- N'importe qui peut écrire un tel lien : vérifiez-le et demandez avant qu'il change quoi que ce soit.
- Essayez-en un avec `xcrun simctl openurl booted myapp://settings` ou `adb shell am start -a android.intent.action.VIEW -d myapp://settings`, ou `app.OpenLinks` dans un test.
- `app_links` liste les hôtes HTTPS des liens universels iOS. Chaque hôte doit servir un fichier `apple-app-site-association` qui nomme l'application ([guide d'Apple](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` lit le lien qui a ouvert l'application.

## App Links Android

Le même `app_links` ouvre les liens HTTPS dans l'application Android :

```yaml
app_links: [example.com, shop.example.com]
```

Une entrée avec un chemin ne prend que ce chemin ou, avec `*` à la fin, tous ceux qui commencent ainsi : `example.com/invite`, `example.com/orders/*`. Sur iOS, le fichier `apple-app-site-association` de l'hôte choisit les chemins.

Chaque hôte sert `/.well-known/assetlinks.json` avec l'ID de l'application et l'empreinte du certificat ([guide d'Android](https://developer.android.com/training/app-links/verify-applinks)).

## Partages entrants sur Android

Listez les types que l'application accepte depuis la feuille de partage, puis recevez-les avec [`mobile.OnShared`](../services.md#ouvrir-des-liens-et-des-fichiers) :

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Partages entrants sur iOS

`build` ajoute une extension de partage qui enregistre ce qui est partagé, pour que l'application le reçoive avec `mobile.OnShared` à sa prochaine ouverture :

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Pour un IPA, donnez à `<id>` et `<id>.share` le même App Group dans leurs profils.
- iOS ne permet pas à une extension de partage d'ouvrir son application. `share_open_app: true` le fait quand même, par un chemin non documenté que la revue de l'App Store peut refuser.
- Les mots de l'extension peuvent être [traduits](../localization.md#les-mots-de-nsgo).

## Aperçus QuickLook

Sur macOS, le Finder peut prévisualiser les documents de l'application et en faire des vignettes avec des vues NSGo :

```yaml
quicklook:
  main: ./cmd/quicklook      # Go main package calling nsgo.RunQuickLook
  # id: dev.example.app.quicklook  # <id>.quicklook by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
quicklook_thumbnail:
  main: ./cmd/thumbnail      # Go main package calling nsgo.RunQuickLookThumbnail
  # id: dev.example.app.thumbnail  # <id>.thumbnail by default
  # types: [dev.example.app.doc]   # defaults to all UTIs declared in file_types
```

Le package de l'aperçu appelle `nsgo.RunQuickLook(Preview)`, qui reçoit le chemin du fichier ; celui de la vignette appelle `nsgo.RunQuickLookThumbnail(Thumbnail)`, qui reçoit le chemin et la taille. Les deux tournent en bac à sable, avec un accès en lecture à ce seul fichier. Les vignettes ne peuvent pas dessiner de vues GPU, de vidéo ni de pages web.

## App Clips

Une App Clip est une petite partie d'une application iOS qui se lance depuis un lien, un code ou une puce NFC sans installation :

```yaml
app_clip:
  main: ./clip              # the clip's main package, the app's own by default
  domains: [example.com]    # whose links open it
  # name: Hello Clip        # "<name> Clip" by default
  # id: dev.example.hello.Clip  # <id>.Clip by default
  # minimum: "17.0"         # 16.0 by default; 17.0 allows 100 MB when only links open it
  # notifications: true     # ask for notifications for a day
  # location: true          # let the clip confirm where it was opened
```

- `mobile.OpenedURL` lit le lien qui l'a ouverte ; `mobile.IsAppClip` dit si le code tourne en App Clip.
- La clip peut faire jusqu'à 15 Mo (100 Mo depuis iOS 17 quand seuls des liens l'ouvrent) ; une clip avec `ui` fait environ 11 Mo.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` la lance seule.
- Les App Clips demandent une équipe Apple Developer payante. Pour l'App Store, signez la clip avec `sign.clip_profile`.
- `mobile.ShowAppClipOverlay` recommande l'application complète.

Pour transmettre des données à l'application complète, partagez un App Group ; les deux utilisent alors les mêmes `cx.DataDir()` et `cx.Storage()` :

```yaml
apple:
  app_group: group.dev.example.hello
```

Voir `examples/appclip`.

## Widgets et Live Activities

`build` et `dev` compilent l'extension de widget avec le compilateur Swift de Xcode. Pour un IPA, donnez à `<id>` et `<id>.widgets` le même App Group et signez l'extension avec `sign.widgets_profile`. Android n'a besoin de rien de plus. Voir [Widgets](../widgets.md) et [Live Activities](../live-activities.md).
