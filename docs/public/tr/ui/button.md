---
title: Button
description: Düğmeler, varyantları ve boyutları, simge düğmeleri ve bağlantılar.
group: Bileşenler
order: 41
---

`ui.Button`, basıldığında `OnPress`'i çalıştırır.

```go preview=button/basic
ui.Button{Text: "Save", OnPress: save}
ui.Button{Text: "Cancel", Variant: ui.ButtonSecondary, OnPress: cancel}
```

## Varyantlar ve boyutlar

- `Variant`: `ButtonPrimary` (varsayılan), `ButtonSecondary`, `ButtonOutline`, `ButtonGhost`, `ButtonTinted`, `ButtonDanger`, `ButtonGhostTinted` veya `ButtonGhostDanger`.
- `Size`: `SizeDefault`, `SizeSmall` veya `SizeLarge`. [`ui.SetAdapt`](../ui.md) dokunmatik boyutlarında düğmeler daha yüksektir.
- `Icon` başa bir simge ekler; `Flex` bir satırın genişliğini paylaşır.

```go preview=button/variants
ui.Button{Text: "Delete", Variant: ui.ButtonOutline, OnPress: remove}
ui.Button{Text: "Continue", Size: ui.SizeLarge, OnPress: next}
ui.Button{Text: "Save", Icon: lucide.Check, Flex: 1, OnPress: save}
```

`Style` düğmeyi yerleştirir; örneğin kapsayıcısını doldurmak için:

```go
ui.Button{Text: "Continue", Size: ui.SizeLarge,
    Style: core.Style{Width: core.Pct(100), Height: core.Pt(50)}, OnPress: next}
```

## Simge düğmeleri

`ui.IconButton` yalnızca bir simgedir. Ona bir `Label` verin: ekran okuyucular onu okur, masaüstleri araç ipucu olarak gösterir.

```go preview=button/icon
ui.IconButton{Icon: lucide.Trash, Label: "Delete", Variant: ui.IconButtonGhost, OnPress: remove}
```

## Durumlar

`Disabled` bir fonksiyon alır, bu yüzden bir sinyali izler:

```go
ui.Button{Text: "Saving…", Disabled: saving.Get, OnPress: save}
```

`Busy`, bir eylem sürerken dönen bir gösterge gösterir ve basışları yok sayar. `BusyLabel` yanında bir mesaj gösterir.

```go preview=button/busy
ui.Button{Text: "Save", Busy: saving.Get, BusyLabel: "Saving…", OnPress: save}
```

`Shortcut`, metnin ardından `⌘↩` gibi tuşları gösterir. Tuşları uygulama kendisi bağlar.

```go
ui.Button{Text: "Send to " + agent, Shortcut: "mod+enter", Variant: ui.ButtonPrimary, Flex: 1, Style: core.Style{MinWidth: core.Pt(0)}, OnPress: send}
```

## Bağlantılar

`ui.Link{Text: "Docs", Href: "/docs"}` vurgu renginde bir bağlantıdır.

## Erişilebilirlik

Bir düğme, metniyle adlandırılmış bir düğme olarak okunur; `Label` adın yerini alır. Return ve Boşluk odaklanmış düğmeye basar.

Kendi görünümünüzde bir düğme mi gerekiyor? [`base.Button`](../authoring/base.md#button) kullanın.
