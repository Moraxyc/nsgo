---
title: Интеграция с системой
description: Запуск при входе, открытие документов и ссылок, приём данных, предпросмотр файлов в QuickLook и App Clips.
group: Сборка и выпуск
order: 82
---

## Запуск при входе

`desktop.SetLaunchAtLogin(cx, on)` запускает приложение при входе в систему, а `desktop.LaunchAtLogin(cx, done)` читает настройку. `desktop.LaunchedAtLogin(cx)` сообщает, пришёл ли этот запуск от входа, чтобы стартовать скрытым. Flatpak спрашивает пользователя через портал. Snap сам объявляет файл автозапуска:

```yaml
apps:
  app:
    command: bin/app
    autostart: app.desktop
```

По умолчанию Flatpak не может прочитать настройку: `desktop.LaunchAtLogin` возвращает последний ответ портала за этот запуск, а после перезапуска — false, пока приложение не задаст её снова. Чтобы читать состояние системы, в том числе после изменений вне приложения, добавьте папку автозапуска в `finish-args` своей копии `flatpak/<id>.yml`, так как каждая сборка записывает этот файл заново:

```yaml
finish-args:
  - --filesystem=xdg-config/autostart:ro
```

У `.flatpak`, который записывает `nsgo build`, этого разрешения нет. Пользователь может выдать его командой `flatpak override --user --filesystem=xdg-config/autostart:ro <id>`.

## Типы файлов

`file_types` регистрирует документы, которые открывает приложение, на macOS, Windows, Linux, iOS, Android и HarmonyOS:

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

Приложение получает их через `desktop.OnOpenFiles`, в том числе когда уже запущено:

```go
desktop.OnOpenFiles(cx, func(paths []string) { open(paths[0]) })
```

- На Windows и Linux открываются пути к файлам среди аргументов запуска; `nsgo.LaunchFiles(parse)` позволяет консольному приложению решать, какие аргументы — файлы.
- iOS, Android и HarmonyOS копируют документы во временные файлы; переместите их в `cx.DataDir()`, чтобы сохранить.
- Android подбирает приложения по типу содержимого, а не по расширению: с собственным расширением приложение предлагается для любого файла неизвестного типа. Чтобы этого избежать, укажите `platforms` без `android`.
- `desktop.AddRecentFile` добавляет в «Недавние» и в Jump List.
- `desktop.SetDockMenu` задаёт действия на значке приложения в Dock или на панели задач.
- `desktop.SetAppIcon` меняет значок запущенного приложения в Dock или на кнопках его окон на панели задач, а `nil` возвращает значок из пакета; замена действует до выхода, поэтому задавайте её при запуске, а в Linux `desktop.CanSetAppIcon` равно false.

## Ссылки

`url_schemes` даёт приложению ссылки вида `myapp://settings`:

```yaml
url_schemes: [myapp]
# app_links: [links.example.com]  # HTTPS hosts for the full app
```

```go
desktop.OnOpenLinks(cx, func(links []string) { show(links[0]) })
```

- На телефонах используйте `mobile.OnOpenLinks`.
- Такую ссылку может написать кто угодно: проверяйте её и спрашивайте, прежде чем она что-то изменит.
- Попробуйте ссылку через `xcrun simctl openurl booted myapp://settings` или `adb shell am start -a android.intent.action.VIEW -d myapp://settings` либо через `app.OpenLinks` в тесте.
- `app_links` перечисляет HTTPS-хосты для универсальных ссылок iOS. Каждый хост должен отдавать файл `apple-app-site-association`, называющий приложение ([руководство Apple](https://developer.apple.com/documentation/xcode/supporting-associated-domains)).
- `mobile.OpenedURL(cx)` читает ссылку, которой открыто приложение.

## App Links на Android

Тот же `app_links` открывает HTTPS-ссылки в приложении Android:

```yaml
app_links: [example.com, shop.example.com]
```

Запись с путём принимает только этот путь, а с `*` в конце — все пути, начинающиеся так: `example.com/invite`, `example.com/orders/*`. На iOS пути выбирает файл `apple-app-site-association` хоста.

Каждый хост отдаёт `/.well-known/assetlinks.json` с ID приложения и отпечатком сертификата ([руководство Android](https://developer.android.com/training/app-links/verify-applinks)).

## Приём данных на Android

Перечислите типы, которые приложение принимает из листа «Поделиться», и получайте их через [`mobile.OnShared`](../services.md#открытие-ссылок-и-файлов):

```yaml
android:
  share_types: [text/plain, 'image/*', application/pdf]
```

## Приём данных на iOS

`build` добавляет расширение «Поделиться», которое сохраняет полученное, чтобы приложение приняло это через `mobile.OnShared` при следующем открытии:

```yaml
apple:
  share_types: [public.url, public.plain-text, public.image, com.adobe.pdf]
  # app_group: group.com.example.app  # defaults to group.<id>
sign:
  # share_profile: assets/Share.mobileprovision
```

- Для IPA дайте `<id>` и `<id>.share` одну App Group в их профилях.
- iOS не позволяет расширению «Поделиться» открывать своё приложение. `share_open_app: true` всё равно делает это, недокументированным путём, который может отклонить проверка App Store.
- Слова расширения можно [перевести](../localization.md#слова-nsgo).

## Предпросмотр в QuickLook

На macOS Finder может показывать предпросмотр и миниатюры документов приложения представлениями NSGo:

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

Пакет предпросмотра вызывает `nsgo.RunQuickLook(Preview)`, который получает путь к файлу; пакет миниатюры вызывает `nsgo.RunQuickLookThumbnail(Thumbnail)`, получающий путь и размер. Оба работают в песочнице с доступом на чтение только к этому файлу. Миниатюры не могут рисовать GPU-представления, видео и веб-страницы.

## App Clips

App Clip — небольшая часть приложения iOS, которая запускается по ссылке, коду или NFC-метке без установки:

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

- `mobile.OpenedURL` читает ссылку, открывшую клип; `mobile.IsAppClip` сообщает, работает ли код как клип.
- Клип может весить до 15 МБ (100 МБ начиная с iOS 17, если его открывают только ссылки); клип с `ui` весит около 11 МБ.
- `nsgo dev -target ios_simulator -clip https://example.com/order?table=12` запускает его отдельно.
- App Clips требуют платной команды Apple Developer. Для App Store подпишите клип через `sign.clip_profile`.
- `mobile.ShowAppClipOverlay` рекомендует полное приложение.

Чтобы передать данные полному приложению, используйте общую App Group; тогда оба используют одни и те же `cx.DataDir()` и `cx.Storage()`:

```yaml
apple:
  app_group: group.dev.example.hello
```

См. `examples/appclip`.

## Виджеты и Live Activities

`build` и `dev` компилируют расширение виджетов компилятором Swift из Xcode. Для IPA дайте `<id>` и `<id>.widgets` одну App Group и подпишите расширение через `sign.widgets_profile`. Android больше ничего не нужно. См. [Виджеты](../widgets.md) и [Live Activities](../live-activities.md).
