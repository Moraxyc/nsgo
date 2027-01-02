---
title: Exécution et débogage
description: Lancer une application partout avec rechargement à chaud, et inspecter ses erreurs, mises à jour, mise en page et vitesse.
group: Chaîne d’outils
order: 55
---

## Lancer

```sh
nsgo dev
```

`dev` compile et ouvre l'application, puis la recompile et la relance à chaque enregistrement. Pendant une session, la fenêtre garde sa taille, son plein écran et, sauf sous Wayland, sa place, et les piles de navigation gardent leurs pages ; `core.DevKeep` garde d'autres états entre les relances.

Lancez-la ailleurs avec `-target`, et choisissez un appareil avec `-device` :

```sh
nsgo dev -target tui                # terminal cells; diagnostics in .nsgo/tui.log
nsgo dev -target web                # in the browser, at the address it prints, on -port (8080 by default)
nsgo dev -target ios_simulator      # in the iOS simulator
nsgo dev -target ios                # on the connected iPhone, signed by Xcode
nsgo dev -target tvos_simulator     # in the Apple TV simulator
nsgo dev -target watchos_simulator  # in the Apple Watch simulator
nsgo dev -target android            # on a connected device or emulator, over adb
nsgo dev -target miniprogram_wechat # in WeChat DevTools (also _qq, _alipay, _douyin)
```

`-h` liste toutes les options. `-host 127.0.0.1` garde le serveur de développement hors du réseau. Les arguments après `--` vont à une app de bureau ou de terminal à chaque démarrage, après les options du moteur : `nsgo dev -- notes.md --port 42`.

Pour des boucles plus rapides : une recompilation pour le simulateur iOS ne remplace que l'exécutable, et `-target android -android-host` exécute Go sur votre machine pendant que l'interface tourne sur le téléphone.

### Services

`dev.services` démarre des processus à côté de l'application, comme une base de données et votre serveur, attend que chacun soit prêt, et les arrête à la fin de `dev` :

```yaml
dev:
  services:
    - name: db
      run: docker compose up db              # sh -c, or cmd /C on Windows, in the project's directory
      ready: 127.0.0.1:5432                  # a host:port that accepts TCP, or an http(s) URL answering below 400
    - name: server
      run: go run ./cmd/server
      ready: http://127.0.0.1:8080/healthz
      watch: [api, server, cmd/server]       # restarts this service alone when their Go or YAML files change
  env:
    SERVER_URL: http://localhost:8080
```

- `watch` relance un service quand ses fichiers changent.
- `dev.env` s'ajoute à l'environnement de l'application sur cette machine.
- `-services=false` les ignore.

## Débogueur Go

Placez [Delve](https://github.com/go-delve/delve/blob/master/Documentation/installation/README.md) dans le `PATH` sous le nom `dlv`, puis :

```sh
nsgo dev -target native -debug
```

Attachez votre éditeur au port qu'affiche Delve. Dans VS Code :

```json
{
  "name": "Attach to NSGo",
  "type": "go",
  "request": "attach",
  "mode": "remote",
  "debugAdapter": "dlv-dap",
  "host": "127.0.0.1",
  "port": 40000
}
```

Dans GoLand, utilisez une configuration **Go Remote**. Après chaque recompilation, rattachez-vous. Fonctionne sur ordinateur.

## Aperçus de composants

Écrivez des fonctions `PreviewXxx` derrière le tag de compilation `nsgopreview` :

```go
//go:build nsgopreview

package components

import "github.com/nsgo-dev/nsgo/core"

func PreviewEmpty(cx *core.Scope) core.Node {
    return core.Text{Content: "No items"}
}
```

```sh
nsgo dev -preview ./components
nsgo dev -target web -preview ./components
```

Choisissez des données, une langue, clair ou sombre, une taille et un sens. Enregistrer garde vos choix. Le tag exclut les aperçus des versions publiées.

## Erreurs

Une compilation en échec ou un panic au rendu s'affiche par-dessus l'application, avec des boutons pour le copier et recompiler. Cmd+R (Ctrl+R ailleurs) recompile à tout moment. La sortie de `log.Print` s'affiche dans le terminal.

`nsgo check` vérifie l'application, contrôle les catalogues, signale les classes Tailwind statiques inconnues et avertit lorsque le code utilise une API NSGo non protégée marquée comme non prise en charge ou partiellement prise en charge sur une cible déclarée dans `nsgo.yaml` (ou passée via `-target`) ; protégez les usages intentionnels avec des balises de compilation Go, des vérifications à l'exécution (telles que `cx.Env().HasWebView()`, `desktop.IsAvailable(cx)`, `cx.Env().OS()`, `runtime.GOOS` ou `core.Show`), ou un commentaire `// nsgo:allow-capability`. Plusieurs chemins placés avant ses options (chacun un répertoire ou une arborescence `dir/...`) sont vérifiés ensemble lorsqu'ils partagent un module, et tour à tour sinon. `-target all` vérifie toutes les plateformes depuis un Mac, et `-format json` affiche chaque erreur et avertissement sous forme d'un seul document JSON sur stdout (`version`, `ok`, `root`, `errors`, `warnings`, `diagnostics`) tout en gardant les lignes de progression sur stderr.

### Journaux des applications Apple empaquetées

Sur les plateformes Apple, le logger Go écrit dans le journal unifié. Dans Console, filtrez par identifiant de bundle, ou :

```sh
log show --last 10m --predicate 'subsystem == "dev.example.hello"'
```

Gardez les secrets hors des journaux : ils sont publics.

### Vues web sous Linux

Sur Ubuntu 24.04 et plus récent, AppArmor peut bloquer le bac à sable de WebKitGTK, et les vues web affichent un espace réservé. Utilisez le profil bubblewrap de votre distribution, comme `bwrap-userns-restrict`, ou faites-en charger un par un administrateur ([un exemple](https://github.com/nsgo-dev/nsgo/blob/main/.github/workflows/test.yml)). Pour le développement local avec des pages de confiance seulement, `WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1` désactive le bac à sable.

## DevTools

```sh
nsgo dev -devtools
```

Les DevTools s'ouvrent dans le navigateur, pour toute cible, téléphones compris :

- **Elements** : l'arbre des vues, avec le composant, la ligne source, le sélecteur de test, le style et la boîte de chaque vue. **Pick** trouve une vue en appuyant dessus.
- **State** : vos signaux et leurs valeurs, modifiables.
- **Profiler** : le temps de chaque mise à jour, et les lignes qui l'ont causée.
- **Causal** : quelles écritures ont exécuté quels calculs.
- **Recorder** : transforme ce que vous faites en test `nsgotest`.
- **Highlight updates** et **Layout** : comme `-highlight` et `-layout` ci-dessous.

Les DevTools demandent le jeton présent dans l'adresse qu'affiche `nsgo dev`, pour que les autres sur votre réseau ne puissent pas y accéder.

## Mises à jour

```sh
nsgo dev -highlight
```

`-highlight` entoure chaque vue qu'une mise à jour change, pour repérer les redessins trop larges.

```sh
nsgo dev -trace
```

`-trace` affiche chaque mise à jour : les vues changées, et les lignes de votre code qui l'ont causée.

```text
── commit 12: 40 items, commit 1.65 ms
   after app/market.go:473 ×4, app/market.go:487 ×4, app/market.go:384
   ran 118 bindings, 18 effects, 5 memos
```

Beaucoup d'écritures depuis une ligne ? Regroupez-les avec `cx.Batch`. `nsgo test -trace` affiche la même chose dans les tests.

## Profils d'exécution

Capturez le CPU, le tas ou une trace d'exécution de l'application en cours :

```sh
nsgo dev -target android -profile cpu -profile-duration 10s
go tool pprof -top .nsgo/profiles/cpu.pprof
```

`-profile heap` et `-profile trace` fonctionnent pareil ; ouvrez les fichiers avec `go tool pprof` ou `go tool trace`.

## Mise en page

```sh
nsgo dev -layout
nsgo dev -layout=bounds,grid=4
```

`-layout` entoure la bordure, la marge intérieure et la marge de chaque vue, et `grid` dessine une grille. Un affichage montre la taille de la fenêtre, et sa règle mesure entre deux points. `Cmd+Option+Shift+L` (`Ctrl+Alt+Shift+L`) l'active ou le désactive.

## Vitesse

```sh
nsgo dev -fps
nsgo dev -release -fps
```

`-fps` affiche les temps d'image et de mise à jour. Mesurez avec `-release`, qui compile comme `nsgo build`.

Pour le temps de démarrage, soustrayez `core.ProcessStart()` du moment où s'affiche votre première image.

## Langues et apparence

```sh
nsgo dev -lang zh-Hans
nsgo dev -lang en-XA   # accented and longer, to find untranslated and cut text
nsgo dev -lang ar-XB   # right to left
```

Voir [Localisation](localization.md).

## Agents

```sh
nsgo dev -automation
nsgo dev -target android -automation
nsgo dev -target web -automation
```

`-automation` permet à un agent IA d'utiliser l'application en cours comme une personne : lister les fenêtres, lire ce qui s'affiche, appuyer, taper, faire défiler, glisser et prendre des captures. Les agents se connectent via MCP avec `nsgo mcp` :

```sh
claude mcp add nsgo -- nsgo mcp
```

Les vues sont nommées par des [sélecteurs de test](testing.md#un-test). Seuls les outils de cette machine ayant le jeton de `.nsgo/automation.yaml` peuvent se connecter.

### Enregistrer un test

Un agent peut transformer ce qu'il a fait en test : `record` sur le premier écran, les étapes, puis `export` vers un fichier `_test.go`. `nsgo test` le rejoue sans l'agent :

```go
func TestRecorded(t *testing.T) {
	app := nsgotest.StartApp(t, App, nsgotest.Size(1280, 800), nsgotest.PendingAlerts())
	app.Press("id:add")
	app.Type("id:name", "Ada")
	app.WaitFor(`text:"Hello, Ada"`, 5*time.Second)
}
```

### Outils MCP définis par l'application

`automation.Register` donne aux agents un outil de votre application :

```go
import (
    "context"
    "encoding/json"

    "github.com/nsgo-dev/nsgo/automation"
    "github.com/nsgo-dev/nsgo/core"
)

func registerSceneTool(cx *core.Scope, sceneID *core.Signal[string]) error {
    return automation.Register(cx, automation.Tool{
        Name:        "current_scene",
        Description: "Read the ID of the active scene",
        InputSchema: json.RawMessage(`{"type":"object"}`),
        Handler: func(_ context.Context, _ json.RawMessage) (any, error) {
            return map[string]string{"id": sceneID.Get()}, nil
        },
    })
}
```

Pour un résultat qui arrive plus tard, utilisez `Start` et appelez `reply` une seule fois :

```go
Start: func(ctx context.Context, _ json.RawMessage, reply func(any, error)) {
    cx.Post(func() {
        if ctx.Err() == nil {
            reply(map[string]string{"id": sceneID.Get()}, nil)
        }
    })
},
```

Les outils n'existent que dans `dev -automation` et les tests. Dans les tests, appelez-les avec `automation.Call`.

## Options de toute compilation

Chaque compilation, empaquetées comprises, accepte ces options :

| Option | Effet |
| --- | --- |
| `--nsgo-fps` | Affiche le moniteur de performances |
| `--nsgo-lang=zh-Hans` | Démarre dans une langue |
| `--nsgo-appearance=dark` | Démarre en `light`, `dark` ou `system` |
| `--nsgo-os=ios` | Exécute une version web comme une autre plateforme, pour prévisualiser sa mise en page |

```sh
./Hello --nsgo-fps                                   # Windows and Linux
open Hello.app --args --nsgo-fps                     # macOS
xcrun simctl launch booted dev.example.hello --nsgo-fps
adb shell am start -n dev.example.hello/dev.oneo.nsgo.NsgoActivity --ez nsgo-fps true --es nsgo-lang de
```

Sur le web, placez-les dans la requête : `?nsgo-fps&nsgo-lang=de`.
