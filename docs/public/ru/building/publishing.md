---
title: Публикация и обновления
description: Публикуйте на GitHub и itch.io и позвольте приложениям обновляться через каналы и поэтапные выпуски.
group: Сборка и выпуск
order: 86
---

## Публикация на GitHub

Компьютерная сборка пишет в `dist/releases` файлы `install.sh` и `install.ps1`, которые устанавливают из репозитория GitHub, указанного в `release.github`, или из Git-удалённого `origin`. Загрузите файлы выпуска:

```sh
gh release create v1.2.0 dist/releases/*.*
```

Пользователи устанавливают или обновляют одной строкой, которую выводит сборка:

```sh
curl -fsSL https://github.com/me/hello/releases/latest/download/install.sh | sh    # macOS and Linux
```

```powershell
irm https://github.com/me/hello/releases/latest/download/install.ps1 | iex         # Windows
```

Скрипты проверяют контрольные суммы и затем используют образ диска, пакетный менеджер Linux или тихий установщик Windows. `HELLO_VERSION=1.1.0` (имя вашего приложения заглавными буквами) выбирает выпуск. Скрипты охватывают все настольные системы из `build.targets`, поэтому, если несколько машин собирают их по частям с `-target`, достаточно загрузить скрипты с любой из них.

## Публикация на itch.io

```yaml
itch:
  project: example/my-game
  channels:
    macos_arm64: osx-arm64-beta
```

С заданным `BUTLER_API_KEY` соберите и загрузите:

```sh
nsgo build -channel none -installers=false -target web,macos_arm64
nsgo publish itch -target web,macos_arm64
```

После первой веб-загрузки установите на itch.io тип игры HTML ([Butler](https://itch.io/docs/butler/pushing.html)).

## Обновления

`updates` заставляет приложение обновляться самостоятельно, как принято на каждой платформе:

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

1. Запустите `nsgo keygen` (или `nsgo keygen -hybrid` для постквантовой пары ключей ML-DSA-65 и Ed25519). Закоммитьте открытый ключ как `updates.key`; секретный храните в `NSGO_UPDATES_KEY` там, где собираются выпуски, например в секрете CI.
2. При наличии `NSGO_UPDATES_KEY` каждая прямая сборка подписывает свои установщики и пишет `nsgo-update.yaml` — подписанный целиком манифест пакетов всех целей, который читают Linux, Windows, macOS и Android. Ещё она пишет `appcast-<target>.xml` — ленту, через которую обновляются копии, собранные NSGo 0.6; когда пользователи перейдут на новую версию, задайте `legacy_appcasts: false`. Загружайте их вместе с установщиками. При замене установщика или APK удаляются старые ленты и их контрольные суммы для этой цели. Каналы Windows используют один установщик, поэтому собирайте их в разных выходных каталогах.
3. `-release-notes notes.md` добавляет [примечания к выпуску](#примечания-к-выпуску), которые показывает запрос обновления.

| Платформа | Как обновляется |
| --- | --- |
| macOS | Приложение скачивает и проверяет новый образ диска, убеждается, что приложение в нём подписано той же командой, и заменяет себя при выходе; в меню приложения появляется «Проверить обновления…». Приложение, которое нельзя заменить, например лежащее в папке без права записи, открывает страницу релиза |
| Windows | Приложение загружает и проверяет новый установщик и тихо запускает его при перезапуске; переносная копия заменяет свой исполняемый файл |
| Linux, Android | Приложение скачивает и проверяет пакет, затем устанавливает его с согласия пользователя |
| iOS | Обновляет App Store |
| Web | `updater.Check` предлагает перезагрузить новую версию |

### Проверка прямого выпуска

Перед объединением лент или загрузкой файлов проверьте один выпуск `direct` без доступа к сети. Команда проверяет подписи установщиков с помощью `updates.key`, а также URL и контрольные суммы SHA-256. Также проверяются подпись `nsgo-update.yaml` и размер каждого пакета. Если нет файла или подписи, проверка завершается ошибкой.

С `-json` даже при неверных флагах или настройках проекта в стандартный вывод поступает отчёт с `passed: false` и `errors`.

```sh
nsgo publish preflight updates -target macos_universal,windows_x64 -channel direct -installers \
  -version 1.2.0 -build-number 12 -previous-build 11 -json
```

Повторите параметры `nsgo build`, включая `-name`, `-id`, `-output` и `-release-channel`, если они заданы. По умолчанию проверяются цели из `build.targets`, для которых создаётся appcast. Каждая цель из `-target` обязательна, если в той же команде её система не исключена через `-skip-installers`. Поле `skipped` перечисляет пропущенные цели. Если проверять нечего, команда завершается ошибкой. С `-previous-build` номер сборки должен увеличиться. Если номера нет, сравниваются версии.

Для проверки интервала передайте тот же `-phased-rollout`, что и при сборке. `-phased-rollout 0` требует немедленного выпуска для всех. `-manifest feed/nsgo-update.yaml` проверяет выпуск в [фиде](#фиды-нескольких-каналов-выпуска), а не в его собственном манифесте.

### Подпись пакетов, собранных в другом месте

`nsgo sign updates` пишет и подписывает `nsgo-update.yaml` для пакетов, собранных не `nsgo build`, например в Nix, ключами из `NSGO_UPDATES_KEY`:

```sh
nsgo sign updates -o dist/nsgo-update.yaml -version 1.2.0 -build-number 12 \
  linux_x64=dist/hello.deb windows_x64:exe=dist/hello.exe
```

- Держите пакеты в папке манифеста: он перечисляет их по относительным путям, так что зеркало папки отдаёт всё.
- Вид пакета определяется по имени файла; если не определяется, укажите его после цели: `dmg`, `zip`, `setup`, `exe`, `deb`, `pacman`, `appimage` или `apk`.
- Манифест, уже лежащий по пути `-o`, служит основой: указанная цель заменяет свои пакеты, а другой манифест в аргументах добавляет свои цели — это нужно, когда разные цели собирали разные машины.
- `-patch-from previous/nsgo-update.yaml` указывает манифест прежнего выпуска, лежащий рядом с его пакетами: для каждого AppImage, переносимого исполняемого файла и APK команда пишет патч от пакета того выпуска рядом с новым (`ПАКЕТ.from-ВЕРСИЯ.patch`) и вносит его в манифест. Выкладывайте патчи вместе с пакетами: копия, установленная из того пакета, скачивает только патч, любая другая — пакет целиком.
- `NSGO_UPDATES_KEY` может содержать несколько секретных ключей через пробел, и каждый подписывает. Повторный запуск команды с другим ключом добавляет его подпись — для смены ключей или перехода на гибридный.

### Фиды нескольких каналов выпуска

Каналы выпуска — это строительные блоки: NSGo не задаёт никаких каналов, кроме потока по умолчанию, и не решает, где их размещать. `nsgo sign feed` объединяет манифесты выпусков в один подписанный фид со свежим выпуском каждого канала, так что можно держать один фид для всех каналов или по фиду на канал на любом хостинге:

```sh
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://example.com/downloads/1.3.0-beta.1/nsgo-update.yaml
```

- Выпуск того же канала и номера сборки заменяет выпуск в фиде. Каждый канал хранит свой новейший выпуск, или `-keep N`, и отбрасывает более старые. Пользователям предлагается только новейший.
- Фид, уже лежащий по пути `-o`, служит основой. Каждый манифест должен быть подписан ключом из `NSGO_UPDATES_KEY`, которым подписывается и результат.
- `MANIFEST=URL` указывает, откуда отдаётся этот манифест, чтобы его пакеты скачивались оттуда, если они лежат не рядом с фидом.

Linux, Windows, macOS и Android читают фид `nsgo-update.yaml` в `updates.feed` и берут новейший выпуск канала пользователя или потока по умолчанию. Какие каналы существуют и какой включает какой, [настраивает](#настройка-во-время-работы) приложение.

Один из вариантов размещения на GitHub, для примера: держите фид рядом с последним стабильным выпуском, который отдаёт `releases/latest/download/`, а на пакеты предварительных выпусков ссылайтесь абсолютными URL.

```sh
# Бета, опубликованная как предварительный выпуск: добавить её в фид последнего стабильного выпуска.
gh release download v1.2.0 -p nsgo-update.yaml -D feed
nsgo sign feed -o feed/nsgo-update.yaml \
  dist/releases/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.3.0-beta.1/nsgo-update.yaml
gh release upload v1.2.0 feed/nsgo-update.yaml --clobber

# Стабильный выпуск: перенести прежний фид в манифест нового выпуска перед загрузкой.
gh release download v1.2.0 -p nsgo-update.yaml -D previous
nsgo sign feed -o dist/releases/nsgo-update.yaml \
  previous/nsgo-update.yaml=https://github.com/OWNER/REPO/releases/download/v1.2.0/nsgo-update.yaml
```

### Примечания к выпуску

Примечания к выпуску пишутся в Markdown. Укажите примечания по умолчанию, которые показывает любой язык без своих, затем каждый перевод с его [тегом языка](../localization.md), например `zh-Hans`:

```sh
nsgo build -release-notes notes.md -release-notes zh-Hans=notes.zh-Hans.md -release-notes ja=notes.ja.md
```

- Примечания до 4 КБ остаются в `nsgo-update.yaml`. Более длинные попадают в `nsgo-update-notes-<версия>.<язык>.md` рядом, который закрепляет подписанный манифест: загружайте их вместе с ним. Примечания на одном языке могут занимать до 64 КБ.
- `nsgo sign updates` принимает тот же `-release-notes`.
- Фид, который хранит прежние выпуски (`nsgo sign feed -keep N`), хранит и их примечания, так что пользователь, отставший на несколько выпусков, видит, что изменилось в каждом.
- Запрос обновления показывает примечания каждого выпуска после версии пользователя простым текстом на языке, который показывает приложение.

### Каналы выпуска и поэтапные выпуски

- `-release-channel beta` предлагает выпуск только пользователям, которые подписались через `updater.SetChannel(cx, "beta")`. Ведите `feed`, объединяющий элементы каналов.
- `-phased-rollout 24h` каждый день охватывает ещё седьмую часть пользователей; ручная проверка получает выпуск сразу.

### Зеркала

Linux, Windows, macOS и Android читают `nsgo-update.yaml` и его пакеты сначала через `updates.mirrors` — каждое зеркало это https-префикс перед полным URL, например `https://mirror.example/https://github.com/OWNER/REPO/releases/latest/download/nsgo-update.yaml`, — а затем из самого фида.

- Источник, сработавший в прошлый раз, пробуется первым. Проверка делит своё время между источниками, а загрузка, остановившаяся на одном, продолжается со следующего.
- Что устанавливать, решают подпись манифеста и SHA-256 каждого пакета, поэтому зеркало может отказать, но не может изменить обновление. Манифест старше уже принятого приложением отклоняется.
- `updater.SetMirrors(cx, list)` заменяет список, например источниками, которые выбрал пользователь; `nil` возвращает список из `nsgo.yaml`. `updater.Mirrors(cx)` сообщает его.
- `updatehttp.Use(client)` из `github.com/nsgo-dev/nsgo/updater/updatehttp` отправляет эти запросы через собственный `*http.Client` приложения, например с прокси пользователя. Только тогда приложение линкует `net/http`.

### Каналы

Канал определяет, кто обновляет приложение. `-channel` переопределяет `updates.channel`:

| Канал | Для | Обновления |
| --- | --- | --- |
| `direct` | GitHub, ваш сайт, Homebrew и winget | Приложение обновляется само |
| `store` | Магазины приложений и Flathub | Магазин ([пакеты для магазинов](stores.md)) |
| `steam` | Steam | Steam ([депо](stores.md#депо-steam)) |
| `none` | Дистрибутивы Linux и перепаковщики | Ничего |

Никогда не загружайте прямую сборку в магазин. Прямые выпуски также пишут Homebrew cask и манифест winget в `dist/releases`. Приложение, установленное магазином, Flatpak, Nix, Scoop или TestFlight, оставляет обновления им.

### Копии в Linux

В Linux приложение при запуске смотрит, откуда взялась его копия, и по умолчанию обновляет только то, что выпустил NSGo:

| Копия | По умолчанию |
| --- | --- |
| AppImage в папке, куда пользователь может писать | Заменяет себя |
| Пакет `.deb` или Arch, который `nsgo build` собрал для `direct` | Устанавливает следующий через apt (иначе dpkg) или pacman, а где нет агента polkit, чтобы спросить пароль, предлагает страницу |
| Исполняемый файл, который ничто не устанавливало, или AppImage только для чтения | Предлагает страницу релиза |
| Любой другой пакет: дистрибутива, PPA или AUR, rpm, Nix, Guix, Homebrew, Flatpak или Snap | Оставляет его своему менеджеру пакетов |

`nsgo build` помечает свои пакеты direct в метаданных (`NSGo-Channel: direct`, `xdata = nsgo-channel=direct`), которых нет у пакета, пересобранного из файлов релиза, поэтому сопровождающим пакетов ничего менять не нужно. Чтобы решать самому, задайте политику до `nsgo.Run`:

```go
updater.Configure(updater.Config{Policy: func(o updater.Origin) updater.Action {
	if o.Manager == "pacman" {
		return updater.ActionPackage // обновлять и сборки из AUR
	}
	return updater.DefaultPolicy(o)
}})
```

Она возвращает `ActionPackage`, `ActionReplace`, `ActionPage` или `ActionNone`: установить пакет, заменить AppImage, предложить страницу или оставить копию как есть.

### Копии в Windows

В Windows копия в папке, куда её установил установщик, запускает установщик следующего выпуска: он тихо устанавливает приложение и снова открывает его, когда обработчики `OnQuitRequest` разрешают выход; если один из них отменяет выход, приложение продолжает работать, а установщик устанавливает обновление при следующем выходе из приложения. `windows.portable: true` дополнительно выпускает один исполняемый файл, `<name>-<version>-windows-<arch>.exe`, для тех, кто запускает его там, куда положил:

| Копия | По умолчанию |
| --- | --- |
| Установлена установщиком, который запустил пользователь или winget | Запускает следующий установщик |
| Переносной исполняемый файл в папке, доступной пользователю для записи | Заменяет себя, оставляя старый файл как `<name>.exe.old` до следующего запуска |
| Любая из них в папке, недоступной для записи | Предлагает страницу выпуска |
| Установлена Scoop или пакетом MSIX либо winget как переносной пакет | Оставляет обновления им |

Переносной исполняемый файл содержит уведомления о лицензиях внутри, поэтому в его пакете не должно быть ничего другого: ни ресурсов, ни библиотек, ни команд, ни `windows.command_line`. `updater.Origin` сообщает об установщике как `Manager: "setup"`, а о переносной копии как `OriginPortable`, и решает та же `Policy`. `Manager` равен `"winget"`, если установщик запустил манифест, который пишет NSGo, или winget установил переносной пакет, и `"Scoop"` или `"MSIX"` для их копий. В macOS приложение, установленное Homebrew cask, — это `OriginBundle` с `Manager: "Homebrew"`, который заменяет себя, как и любой другой, поскольку cask указывает `auto_updates true`.

### Проверка из приложения

- `updater.Check(cx)` проверяет сейчас, как пункт меню; `updater.CheckInBackground(cx)` сообщает только о новом; `updater.CheckDaily(cx)` — не чаще раза в день.
- `updater.Status(cx)` следит за состоянием, включая прогресс загрузки на Linux, Windows, macOS и Android.
- `updater.SetAutomaticChecks`, `updater.SetAutomaticDownloads` и `updater.SetChannel` сохраняют выбор пользователя.
- С автоматической загрузкой, `updates.automatic_downloads`, фоновая проверка скачивает новую версию без вопроса: Linux, Windows и macOS устанавливают её при выходе из приложения, а Android предлагает после загрузки.
- `updater.CapabilityOf(cx)` сообщает, как обновляется эта копия, а в Linux, Windows и macOS — и откуда она взялась (`Origin`), без сетевого запроса.

Сборки разработки никогда не обновляются.

### Свой интерфейс обновления

`updater.Check` показывает уведомления NSGo. Чтобы показать свои, используйте те же шаги:

```go
updater.Find(cx, false, func(u updater.Update) {
	if !u.Found() {
		return
	}
	// Покажите u.Version и заметки из u.Releases: каждый выпуск после запущенного.
	if u.Size == 0 {
		cx.OpenURL(u.Page, nil) // эта копия не может установить его сама
		return
	}
	updater.Download(cx, u, func(err error) {
		if err == nil {
			updater.InstallOnQuit(cx) // или updater.Install(cx, nil), чтобы перезапуститься сразу
		}
	})
})
```

- `true` в `Find` проверяет так же, как автоматические проверки, с поэтапным выпуском. Он находит и версию, которую пользователь пропустил в окне NSGo: не сообщайте о `updater.Status(cx).Skipped`.
- `Notes` каждого выпуска — это Markdown на языке, который показывает приложение, иначе примечания по умолчанию. У примечаний в файле рядом с манифестом `Markdown` пуст, пока их не прочтёт `updater.LoadNotes(cx, r.Notes, func(markdown string, err error) {…})`. Показывайте их через `ui.TextView{Markdown: markdown}`.
- `updater.Status(cx)` следит за загрузкой (`Phase`, `Loaded`, `Total`), пока обновление не будет готово (`PhaseReady`).
- `Install` устанавливает сразу и перезапускает. `InstallOnQuit` устанавливает при выходе из приложения в Linux, Windows и macOS; установщик Android спрашивает пользователя, поэтому там используйте `Install`.

### Настройка во время работы

`updater.Configure` перед `nsgo.Run` заменяет то, что `nsgo build` берёт из `updates` в `nsgo.yaml`, для приложений, собранных иначе, например через `go build` или Nix, или решающих при запуске:

```go
updater.Configure(updater.Config{
	Version:  version, // как задаёт ваша сборка
	Feed:     "https://example.com/downloads/nsgo-update.yaml",
	Keys:     []string{"mldsa65-ed25519:…"}, // updates.key
	Feeds:    map[string]string{"nightly": "https://example.com/nightly/nsgo-update.yaml"},
	Channels: map[string][]string{"nightly": {"beta", ""}},
	Schedule: &updater.Schedule{Checks: true, Downloads: true},
})
nsgo.Run(app)
```

- Каждое заданное поле заменяет значение из `nsgo.yaml`; пустое его сохраняет. Есть также `Mirrors`, `Target` и `Policy`.
- Сборка, сделанная не `nsgo build`, обновляется сама, как только указывает фид; `nsgo dev` никогда не проверяет.
- `Feeds` даёт каналу собственный манифест, а `Channels` говорит, какие ещё каналы берёт канал. Канал, которого там нет, берёт свои выпуски и выпуски потока по умолчанию.
- Linux, Windows, macOS и Android читают её.
