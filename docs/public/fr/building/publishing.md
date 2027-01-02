---
title: Publication et mises à jour
description: Publier sur GitHub et itch.io, et laisser les applications se mettre à jour via des canaux et des déploiements progressifs.
group: Compilation et publication
order: 86
---

## Publier sur GitHub

Une compilation de bureau écrit `install.sh` et `install.ps1` dans `dist/releases`, qui installent depuis le dépôt GitHub de `release.github`, ou le remote Git `origin`. Téléversez les fichiers de la version :

```sh
gh release create v1.2.0 dist/releases/*.*
```

Les utilisateurs installent ou mettent à jour en une ligne, qu'affiche la compilation :

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Les scripts vérifient les sommes de contrôle, puis utilisent l'image disque, le gestionnaire de paquets Linux ou l'installeur Windows silencieux. `HELLO_VERSION=1.1.0` (le nom de votre application en majuscules) choisit une version. Les scripts couvrent tous les systèmes de bureau de `build.targets` ; si plusieurs machines en compilent chacune une partie avec `-target`, il suffit de téléverser les scripts de l'une d'elles.

## Publier sur itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

Avec `BUTLER_API_KEY` défini, compilez et téléversez :

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

Après le premier téléversement web, réglez le type de jeu sur HTML sur itch.io ([Butler](https://itch.io/docs/butler/pushing.html)).

## Mises à jour

`updates` fait que l'application se met à jour elle-même, à la façon de chaque plateforme :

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

1. Lancez `nsgo keygen` (ou `nsgo keygen -hybrid` pour une paire post-quantique ML-DSA-65 et Ed25519). Commitez la clé publique en `updates.key` ; gardez la clé secrète dans `NSGO_UPDATES_KEY` là où se compilent les versions, comme un secret de CI.
2. Avec `NSGO_UPDATES_KEY`, chaque compilation directe signe ses installeurs et écrit `nsgo-update.yaml`, un manifeste signé des paquets de toutes les cibles, que lisent Linux, Windows, macOS et Android. Elle écrit aussi `appcast-<target>.xml`, le flux par lequel se mettent à jour les copies compilées avec NSGo 0.6 ; mettez `legacy_appcasts: false` une fois vos utilisateurs passés à la nouvelle version. Téléversez-les avec les installeurs. Le remplacement d’un installeur ou d’un APK supprime les anciens flux et leurs sommes de contrôle pour cette cible. Les canaux Windows partagent le même installeur, donc utilisez un dossier de sortie par canal.
3. `-release-notes notes.md` ajoute des [notes de version](#notes-de-version), que l'invite de mise à jour affiche.

| Plateforme | Comment elle se met à jour |
| --- | --- |
| macOS | L’application télécharge et vérifie la nouvelle image disque, contrôle que l’application qu’elle contient est signée par la même équipe et se remplace en quittant ; le menu de l’application reçoit Rechercher des mises à jour…. Une application qu’elle ne peut pas remplacer, par exemple dans un dossier non accessible en écriture, ouvre la page de la version |
| Windows | L'application télécharge et vérifie le nouvel installeur, puis le lance en silence en redémarrant ; une copie portable remplace son exécutable |
| Linux, Android | L'application télécharge et vérifie le paquet, puis l'installe avec le consentement de l'utilisateur |
| iOS | L'App Store la met à jour |
| Web | `updater.Check` propose de recharger une nouvelle version |

### Vérifier une distribution directe

Avant de fusionner les flux ou de téléverser les fichiers, vérifiez hors ligne une seule version `direct`. La commande vérifie les signatures des installateurs avec `updates.key`, les URL et les sommes de contrôle SHA-256. La signature de `nsgo-update.yaml` et la taille de chaque paquet sont aussi vérifiées. Tout fichier ou signature manquant entraîne un échec.

Avec `-json`, même en cas d’options ou de paramètres de projet incorrects, la sortie standard contient un rapport avec `passed: false` et `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Reprenez les valeurs fournies à `nsgo build`, y compris `-name`, `-id`, `-output` et `-release-channel` le cas échéant. Par défaut, la commande vérifie les cibles de `build.targets` qui produisent des appcasts. Chaque cible indiquée par `-target` est exigée sauf si la même commande exclut son système via `-skip-installers`. `skipped` indique les cibles ignorées. La vérification échoue si aucune cible ne reste. Avec `-previous-build`, le numéro de build doit augmenter ou, à défaut, la version.

Passez le même `-phased-rollout` que lors de la compilation pour vérifier l’intervalle. `-phased-rollout 0` exige une diffusion immédiate pour tous. `-manifest feed/nsgo-update.yaml` vérifie la version dans un [flux](#flux-de-plusieurs-canaux-de-publication) plutôt que dans son propre manifeste.

### Signer des paquets compilés ailleurs

`nsgo sign updates` écrit et signe `nsgo-update.yaml` pour des paquets que `nsgo build` n’a pas produits, comme ceux d’une compilation Nix, avec les clés de `NSGO_UPDATES_KEY` :

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Gardez les paquets dans le dossier du manifeste : il les liste par chemins relatifs, donc un miroir du dossier sert tout.
- Le nom du fichier donne le type de chaque paquet ; sinon, indiquez-le après la cible : `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` ou `apk`.
- Un manifeste déjà présent à `-o` sert de base : une cible indiquée remplace ses paquets, et un autre manifeste passé en argument ajoute ses cibles, comme il le faut quand des machines ont compilé des cibles différentes.
- `-patch-from previous/nsgo-update.yaml` désigne le manifeste d’une version antérieure, à côté de ses paquets : pour chaque AppImage, exécutable portable et APK, il écrit un correctif depuis le paquet de cette version à côté du nouveau (`PAQUET.from-VERSION.patch`) et le liste. Publiez les correctifs avec les paquets : une copie installée depuis ce paquet ne télécharge que le correctif, toute autre le paquet entier.
- `NSGO_UPDATES_KEY` peut contenir plusieurs clés secrètes séparées par des espaces, et chacune signe. Relancer la commande avec une autre clé ajoute sa signature, pour changer de clé ou passer à une clé hybride.

### Flux de plusieurs canaux de publication

Les canaux de publication sont des briques : NSGo n’en nomme aucun en dehors du flux par défaut et ne décide pas où ils sont hébergés. `nsgo sign feed` fusionne des manifestes de version en un seul flux signé qui liste la version la plus récente de chaque canal, pour tenir un flux de tous les canaux, ou un par canal, sur n’importe quel hébergeur :

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Une version du même canal et du même numéro de build remplace celle du flux. Chaque canal garde sa version la plus récente, ou `-keep N`, et abandonne les plus anciennes. Seule la plus récente est proposée aux utilisateurs.
- Un flux déjà présent à `-o` sert de base. Chaque manifeste doit être signé par une clé de `NSGO_UPDATES_KEY`, qui signe le résultat.
- `MANIFEST=URL` indique où ce manifeste est servi, pour que ses paquets se téléchargent de là quand ils ne sont pas à côté du flux.

Linux, Windows, macOS et Android lisent le flux `nsgo-update.yaml` sous `updates.feed` et prennent la version la plus récente du canal de l’utilisateur ou du flux par défaut. Quels canaux existent et lesquels en incluent d’autres, c’est à l’app de le [configurer](#configurer-au-lancement).

Une organisation possible sur GitHub, à titre d’exemple : gardez le flux à côté de la dernière version stable, que sert `releases/latest/download/`, et désignez les paquets des préversions par URL absolue.

```sh
# Une bêta publiée en préversion : l’ajouter au flux de la dernière version stable.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Une version stable : reprendre le flux précédent dans le manifeste de la nouvelle version avant de l’envoyer.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Notes de version

Les notes de version sont en Markdown. Donnez les notes par défaut, qu'affiche toute langue sans les siennes, puis chaque traduction avec son [étiquette de langue](../localization.md), comme `zh-Hans` :

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Les notes de 4 Ko au plus restent dans `nsgo-update.yaml`. Les plus longues vont dans `nsgo-update-notes-<version>.<langue>.md` à côté, que le manifeste signé fixe : téléversez-les avec lui. Les notes d'une langue peuvent faire jusqu'à 64 Ko.
- `nsgo sign updates` accepte le même `-release-notes`.
- Un flux qui garde des versions antérieures (`nsgo sign feed -keep N`) garde leurs notes, si bien qu'un utilisateur en retard de plusieurs versions voit ce qui a changé dans chacune.
- L'invite de mise à jour affiche les notes de chaque version depuis celle de l'utilisateur, en texte brut, dans la langue qu'affiche l'app.

### Canaux de publication et déploiements progressifs

- `-release-channel beta` ne propose une version qu'aux utilisateurs inscrits avec `updater.SetChannel(cx, "beta")`. Maintenez un `feed` qui fusionne les éléments des canaux.
- `-phased-rollout 24h` atteint un septième d'utilisateurs de plus chaque jour ; une vérification manuelle l'obtient tout de suite.

### Miroirs

Linux, Windows, macOS et Android lisent `nsgo-update.yaml` et ses paquets d’abord via `updates.mirrors`, chacun un préfixe https placé devant l’URL complète, comme `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, puis depuis le flux lui-même.

- La source qui a fonctionné la dernière fois passe en premier. Une vérification donne à chaque source une part de son temps, et un téléchargement qui s’arrête sur l’une reprend sur la suivante.
- La signature du manifeste et le SHA-256 de chaque paquet décident de ce qui s’installe : un miroir peut échouer mais pas modifier une mise à jour. Un manifeste plus ancien qu’un manifeste déjà accepté par l’app est refusé.
- `updater.SetMirrors(cx, list)` remplace la liste, par exemple par des sources choisies par l’utilisateur ; `nil` rétablit celle de `nsgo.yaml`. `updater.Mirrors(cx)` la renvoie.
- `updatehttp.Use(client)`, de `github.com/nsgo-dev/nsgo/updater/updatehttp`, envoie ces requêtes par le `*http.Client` de l’app, par exemple un client avec le proxy de l’utilisateur. Ce n’est qu’alors que l’app lie `net/http`.

### Canaux

Le canal décide qui met à jour l'application. `-channel` remplace `updates.channel` :

| Canal | Pour | Mises à jour |
| --- | --- | --- |
| `direct` | GitHub, votre site web, Homebrew et winget | L'application se met à jour elle-même |
| `store` | Les stores d'applications et Flathub | Le store s'en charge ([paquets de store](stores.md)) |
| `steam` | Steam | Steam s'en charge ([dépôts](stores.md#dépôts-steam)) |
| `none` | Distributions Linux et réempaqueteurs | Rien |

Ne téléversez jamais une compilation directe sur un store. Les publications directes écrivent aussi un cask Homebrew et un manifeste winget dans `dist/releases`. Une application installée par un store, Flatpak, Nix, Scoop ou TestFlight lui laisse les mises à jour.

### Copies sous Linux

Sous Linux, l'app regarde au démarrage d'où vient sa copie et, par défaut, ne met à jour que ce que NSGo a publié :

| Copie | Par défaut |
| --- | --- |
| Un AppImage dans un dossier où l'utilisateur peut écrire | Se remplace lui-même |
| Un paquet `.deb` ou Arch que `nsgo build` a produit pour `direct` | Installe le suivant via apt (sinon dpkg) ou pacman, ou propose la page là où aucun agent polkit ne peut demander le mot de passe |
| Un exécutable que rien n'a installé, ou un AppImage en lecture seule | Propose la page de la version |
| Tout autre paquet : celui d'une distribution, d'un PPA ou de l'AUR, rpm, Nix, Guix, Homebrew, Flatpak ou Snap | Le laisse à son gestionnaire de paquets |

`nsgo build` marque ses paquets direct dans leurs métadonnées (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), qu'un paquet reconstruit à partir des fichiers de la version ne porte pas : les empaqueteurs n'ont rien à changer. Pour décider vous-même, définissez une politique avant `nsgo.Run` :

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // mettre aussi à jour les builds de l'AUR
	}
	return updater.DefaultPolicy(o)
}})
```

Elle renvoie `ActionPackage`, `ActionReplace`, `ActionPage` ou `ActionNone` : installer le paquet, remplacer l'AppImage, proposer la page ou laisser la copie telle quelle.

### Copies sous Windows

Sous Windows, une copie dans le dossier où l'installeur l'a installée lance l'installeur de la version suivante, qui installe en silence et relance l'application une fois que ses gestionnaires `OnQuitRequest` la laissent quitter ; si l'un d'eux annule, l'application continue de tourner et l'installeur installe quand l'application quitte la fois suivante. `windows.portable: true` publie en plus l'exécutable seul, `<name>-<version>-windows-<arch>.exe`, pour qui le lance là où il l'a posé :

| Copie | Par défaut |
| --- | --- |
| Installée par l'installeur, lancé par l'utilisateur ou par winget | Lance l'installeur suivant |
| L'exécutable portable, dans un dossier où l'utilisateur peut écrire | Se remplace lui-même et garde l'ancien sous `<name>.exe.old` jusqu'au prochain lancement |
| L'une ou l'autre, dans un dossier où l'utilisateur ne peut pas écrire | Propose la page de la version |
| Installée par Scoop ou un paquet MSIX, ou par winget comme paquet portable | Leur laisse les mises à jour |

L'exécutable portable porte ses mentions de licence en lui-même, donc son paquet ne doit rien contenir d'autre : ni ressources, ni bibliothèques, ni commandes, ni `windows.command_line`. `updater.Origin` signale l'installeur par `Manager: "setup"` et une copie portable par `OriginPortable`, et la même `Policy` décide. `Manager` vaut `"winget"` quand le manifeste écrit par NSGo a lancé l'installeur ou que winget a installé un paquet portable, et `"Scoop"` ou `"MSIX"` pour leurs copies. Sur macOS, l'application installée par un cask Homebrew est un `OriginBundle` avec `Manager: "Homebrew"`, qui se remplace lui-même comme tout autre, puisque le cask indique `auto_updates true`.

### Vérifier depuis l'application

- `updater.Check(cx)` vérifie maintenant, comme l'élément de menu ; `updater.CheckInBackground(cx)` ne parle que s'il y a du nouveau ; `updater.CheckDaily(cx)` au plus une fois par jour.
- `updater.Status(cx)` suit l'état, y compris la progression du téléchargement sur Linux, Windows, macOS et Android.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` et `updater.SetChannel` gardent les choix de l'utilisateur.
- Avec les téléchargements automatiques, `updates.automatic_downloads`, une vérification en arrière-plan télécharge une nouvelle version sans demander : Linux, Windows et macOS l’installent quand l’app quitte, et Android la propose une fois téléchargée.
- `updater.CapabilityOf(cx)` dit comment cette copie se met à jour et, sous Linux, Windows et macOS, d'où elle vient (`Origin`), sans requête réseau.

Les compilations de développement ne se mettent jamais à jour.

### Votre propre interface de mise à jour

`updater.Check` affiche les alertes de NSGo. Pour afficher les vôtres, suivez les mêmes étapes qu’elle :

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// Affichez u.Version et les notes de u.Releases : chaque version depuis celle qui tourne.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // cette copie ne peut pas l’installer elle-même
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // ou updater.Install(cx, nil) pour redémarrer tout de suite
		}
	})
})
```

- `true` pour `Find` vérifie comme les vérifications automatiques, déploiements progressifs compris. Il trouve aussi une version que l’utilisateur a ignorée dans la fenêtre de NSGo : ne signalez pas `updater.Status(cx).Skipped`.
- Les `Notes` de chaque version sont en Markdown dans la langue qu'affiche l'app, sinon celles par défaut. Les notes gardées dans un fichier à côté du manifeste ont un `Markdown` vide jusqu'à ce que `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})` les lise. Affichez-les avec `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` suit le téléchargement (`Phase`, `Loaded`, `Total`) jusqu’à ce que la mise à jour soit prête (`PhaseReady`).
- `Install` installe tout de suite et redémarre. `InstallOnQuit` installe quand l’app quitte, sous Linux, Windows et macOS ; l’installeur d’Android demande à l’utilisateur, donc utilisez-y `Install`.

### Configurer au lancement

`updater.Configure`, avant `nsgo.Run`, remplace ce que `nsgo build` prend dans `updates` de `nsgo.yaml`, pour les apps construites autrement, avec `go build` ou Nix par exemple, ou qui décident au démarrage :

```go
updater.Configure(updater.Config{
	Version:  version, // tel que votre build le fixe
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Chaque champ renseigné remplace celui de `nsgo.yaml` ; un champ vide le garde. `Mirrors`, `Target` et `Policy` existent aussi.
- Un build que `nsgo build` n’a pas fait se met à jour seul dès qu’il nomme un flux ; `nsgo dev` ne vérifie jamais.
- `Feeds` donne à un canal son propre manifeste, et `Channels` dit quels canaux un canal prend en plus. Un canal qu’il ne nomme pas prend les siens et ceux du flux par défaut.
- Linux, Windows, macOS et Android la lisent.
