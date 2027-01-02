---
title: Widgets
description: Afficher les vues de l'application sur l'écran d'accueil, l'écran verrouillé, le bureau du Mac et le lanceur Android.
group: Fonctionnalités plateforme
order: 74
---

Les widgets montrent un aperçu de l'application, qu'elle tourne ou non, sur iPhone, iPad, Mac et Android.

## Un type de widget

Déclarez chaque type dans `nsgo.yaml` :

```yaml
widgets:
  - kind: counter
    name: Counter                 # affiché dans la galerie de widgets du système
    description: Shows the count.
    families: [small, medium, circular]  # également large, extra_large, rectangular et inline
    # platforms: [ios, android]   # les plateformes qui ont ce type, parmi ios, macos et android ; toutes par défaut
# apple: { app_group: group.dev.example.hello }  # l’App Group partagé, group.<id> par défaut
```

`build` compile l'extension de widget Apple avec le compilateur Swift de Xcode ; Android dessine le même contenu en App Widgets. `name` et `description` peuvent être des clés de catalogue, pour les traduire. Avec un build iOS `-embed`, le projet Xcode de l'hôte signe l'extension ([intégration](embedding.md#ios-et-tvos)).

Une compilation Mac App Store demande `apple.app_group` et les profils `sign.macos_profile` et `sign.widgets_profile` ([stores](building/stores.md)).

## Une chronologie

`widget.Update` fixe ce qu'affiche un type, sous forme d'entrées entre lesquelles le système bascule à leurs dates, sans l'application :

```go
err := widget.Update("counter", widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Count", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Text{Content: strconv.Itoa(n), Style: widget.Style{FontSize: 44, FontWeight: core.FontWeightBold}},
	}},
})
```

- Une `Date` nulle signifie maintenant.
- `Entry.Families` donne à une famille sa propre vue ; `Entry.URL` ouvre l'application au toucher.
- En arrière-plan, iOS autorise quelques dizaines de mises à jour par jour.
- `widget.Available` dit si les widgets fonctionnent ; il peut s'exécuter avant `nsgo.Run`.

## Vues

Les vues de widget se disposent comme en SwiftUI : `Text`, `Symbol`, `Image`, `Column`, `Row`, `Stack`, `Spacer`, `Divider`, `Rectangle`, `Progress`, `Gauge` et `Date`, dont les formats `Timer` et `Relative` comptent d'eux-mêmes :

```go
widget.Entry{
	View: widget.Column{Style: widget.Style{Gap: 4}, Children: []widget.View{
		widget.Text{Content: "Next hour in", Style: widget.Style{TextStyle: widget.Caption, Color: widget.Secondary}},
		widget.Date{Time: hour, Format: widget.Timer, Style: widget.Style{TextStyle: widget.Title2, FontVariant: core.FontTabularNums}},
		widget.Progress{Value: 0.4, Style: widget.Style{Color: widget.Accent}},
	}},
}
```

`widget.Primary`, `Secondary` et `Accent` suivent l'apparence.

## Boutons

`widget.Button` exécute `widget.OnAction` sans ouvrir l'application, sur Android ainsi que sur iOS 17 et macOS 14 et plus récents. Enregistrez le gestionnaire dans `main`, avant `nsgo.Run`, et appelez `widget.Update` avant qu'il ne rende la main :

```go
widget.Button{Action: "refresh", Children: []widget.View{
    widget.Text{Content: "Refresh"},
}}
```

## Android

Le lanceur choisit une famille selon la taille du widget. Les liens ouvrent l'application via un schéma de `url_schemes`. Les entrées futures peuvent arriver en retard en arrière-plan. Un `Timer` garde la graisse, le style et l'italique de sa police, mais Android n'a pas de style arrondi et, avant Android 12, les graisses 200, 600 et 800 s'affichent avec la plus proche de la police du système. Apple ne concède ses symboles que pour ses propres plateformes : donnez donc à chaque `Symbol` un `SVG` à dessiner ici, comme `lucide.Droplet()`. Son `currentColor` prend la couleur du style et ses propres couleurs restent. Sans lui, quelques noms simples, comme `plus`, affichent un caractère ; tout autre ne dessine rien et journalise un avertissement. Un AAR `-embed` emporte aussi les widgets : un hôte Gradle les a donc avec Play Billing ([intégration](embedding.md#android)). Si l'application ne tourne pas, un appui sur un bouton la démarre en arrière-plan, sans ses vues. Android peut la fermer peu après le retour du gestionnaire : enregistrez donc ce qu'il modifie dans un fichier, par exemple sous `core.AppDirs(id).Data`. Les appuis peuvent arriver en retard si l'utilisateur restreint l'usage de la batterie et, après un arrêt forcé, les boutons ne font rien tant que l'application n'est pas ouverte.
