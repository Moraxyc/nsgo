---
title: Файлы и хранилище
description: Выбирайте и сохраняйте файлы и фото, читайте встроенные ресурсы, храните данные, синхронизируйте через облако и храните секреты.
group: Возможности платформ
order: 65
---

## Фото и файлы

`cx.PickImages` показывает системный выбор фото:

```go
cx.PickImages(core.PickOptions{Limit: 1, MaxDimension: 2048}, func(files []core.PickedFile) {
	if len(files) == 1 {
		avatar.Set(files[0].Data)
	}
})
```

- `cx.TakePhoto` открывает камеру; `cx.Env().CanTakePhoto` сообщает, есть ли она.
- `cx.ScanCode` сканирует QR-код или штрихкод; считайте его текст недоверенным. Нужны `NSCameraUsageDescription` и разрешение `CAMERA` на Android.
- `cx.PickFiles` выбирает файлы, `cx.PickDirectories` — папки, а `cx.SaveFile` показывает диалог сохранения. `SaveOptions.Accept` может отклонить место назначения до записи.
- С `Multiple` функции `PickFiles`, `PickMedia` и `PickDirectories` возвращают всё, что выбрал пользователь, если вы не задали `Limit`. `PickImages` держит каждое изображение в памяти, поэтому останавливается на `core.MaxPicked` (100), если `Limit` не говорит иного. Большинство системных диалогов позволяют выбрать больше предела: тогда `OnOverLimit` сообщает, сколько было выбрано, прежде чем `done` получит первые. У некоторых систем есть собственный предел, например 500 в HarmonyOS и 100 в мини-программах.
- `PickDirectoriesOptions.Persist` сохраняет доступ к папке между запусками: сохраните её `Token`, а потом откройте снова через `cx.OpenDirectory`.
- `PickDirectoriesOptions.Write` позволяет приложению писать в папку через `Create`, `Mkdir`, `Rename` и `Remove` у `Directory`, в том числе на Android, где у папки нет `Path`; там вызывайте их вне горутины приложения и переименовывайте только внутри одной папки. Без `Write` они завершаются ошибкой `fs.ErrPermission`, а в вебе писать в папку нельзя.
- На Android в папке могут быть файлы, размер которых поставщик не сообщает, например некоторые облачные: `Size()` их `fs.FileInfo` равен -1, а 0 — только у пустого файла. Не включайте такой файл в общий объём или показывайте его прогресс без общего объёма.
- `cx.PickScreenColor` берёт цвет из любого места экрана.

Тесты отвечают на диалоги выбора вместо системного интерфейса через `app.PickImages`, `app.PickFiles` и подобные.

### Сохранение фото

`mobile.SavePhoto` добавляет изображение в медиатеку на iOS и Android. iOS нужен `NSPhotoLibraryAddUsageDescription`. На компьютерах используйте `cx.SaveFile`.

### Встроенные ресурсы

Файлы в `resources/` поставляются с приложением. Читайте файл через `cx.ReadAsset("asset:maps/level.bin", done)`; отсутствующий файл даёт `core.ErrAssetNotFound`.

Файлы с точкой в начале имени и файлы, похожие на учётные данные, например `*.pem` или `credentials.json`, при упаковке отклоняются. Явно укажите безопасный файл:

```yaml
build:
  allow_resources:
    - resources/.well-known/
    - resources/certs/public-ca.pem
```

## Хранилище

`cx.Storage()` хранит строки по ключу на устройстве:

```go
store := cx.Storage()
if tab, ok := store.GetItem("tab"); ok {
	selected.Set(tab)
}
if err := store.SetItem("tab", "library"); err != nil {
	log.Printf("settings could not be saved: %v", err)
}
```

- Чтение следует изменениям. `SetItem` завершается ошибкой, если значение увеличило бы хранилище сверх квоты, по умолчанию 5 МиБ.
- `cx.DataDir()` и `cx.CacheDir()` хранят файлы побольше; `cx.LogsDir()` — логи.
- В вебе хранилище — это `localStorage`; для большего объёма задайте [`web.storage: indexeddb`](web.md#веб-хранилище).
- Хранилище не шифруется: храните токены в [секретах](#секреты).

### Папки пользователя

`desktop.UserDir` возвращает папку «Документы», «Загрузки», «Рабочий стол», «Изображения», «Музыка» или «Видео» на компьютерах. В других местах он завершается ошибкой, и приложение спрашивает через диалог выбора:

```go
dir, err := desktop.UserDir(cx, desktop.DownloadsDir)
if err != nil {
	dir = cx.DataDir()
}
```

### Отчёты о сбоях

Выпускные сборки сохраняют трассировки сбоев. `cx.CrashReports()` перечисляет их при следующем запуске; `Open()` читает отчёт, а `Acknowledge()` удаляет его.

## Место на диске

`cx.DiskSpace` сообщает общий и свободный объём. Сборки Apple должны объявить причину в `apple.privacy.accessed_apis` ([причины Apple](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitype)).

## Облачное хранилище

Пакет `cloud` синхронизирует небольшие записи и файлы между устройствами: через iCloud на платформах Apple и Play Games Saved Games на Android:

```go
if cx.Env().CanUseCloudStorage() {
	cloud.WriteFile(cx, "saves/slot1.sav", saveBytes, func(err error) {
		if err != nil {
			status.Set(err.Error())
		}
	})
}

cloud.WatchChanges(cx, func(ev cloud.ChangeEvent) {
	reload(ev.Keys, ev.Files)
})

cloud.OnConflict(cx, func(c cloud.Conflict) {
	_ = c.Resolve(mergeSaves(c.Local, c.Remote))
})
```

Включите iCloud в `nsgo.yaml`; профиль подписи должен это разрешать:

```yaml
cloud:
  kv_store: true
  containers:
    - iCloud.com.example.myapp
```

Без бэкенда, как на Windows, Linux и в вебе, вызовы возвращают `cloud.ErrUnavailable`. В Steam Auto-Cloud синхронизирует `cx.DataDir()` без кода.

## Секреты

`cx.Secrets()` хранит токены и пароли в защищённом хранилище системы. Вызовы могут ждать, поэтому выполняйте их в горутине:

```go
secrets := cx.Secrets()
go func() {
	token, ok, err := secrets.Get("refresh-token")
	cx.Post(func() {
		if err == nil && ok {
			login(token)
		}
	})
}()
```

| Платформа | Где хранится секрет |
| --- | --- |
| macOS | Обычный пароль в связке ключей входа: `kSecAttrService` — служба, `kSecAttrAccount` — учётная запись |
| iOS, tvOS, watchOS | Обычный пароль в связке ключей, таким же образом |
| Windows | Обычные учётные данные в Диспетчере учётных данных с целью `service/account`, не более 2560 байт |
| Linux | Элемент Secret Service (GNOME Keyring, KWallet) с атрибутами `service` и `account`; недоступно, если в сеансе такая служба не запущена или у неё нет связки ключей по умолчанию |
| Android | Шифруется ключом AES из Android Keystore, хранится в закрытых файлах приложения вне резервных копий; при чтении также используются значения, которые `expo-secure-store` зашифровал в свои `SharedPreferences` `SecureStore` |
| Мини-программы WeChat | Хранилище, шифруемое платформой (`wx.setStorage` / `wx.getStorage` с `encrypt: true`, базовая библиотека 2.21.3+); недоступно в более старых базовых библиотеках |
| Веб, другие мини-программы | Недоступно (`core.ErrSecretsUnavailable`): у браузеров нет защищённого ОС клиентского хранилища секретов (храните веб-сеансы в устанавливаемых сервером cookie `HttpOnly`), а у мини-программ QQ, Alipay и Douyin нет шифруемого хранилища |

Переходите с другого фреймворка? Задайте `Service`, а на Apple — `AccessGroup`, чтобы читать записи, которые он создал:

```go
s := cx.Secrets()
s.Service = "app:no-auth" // the service an earlier build used
s.Accessible = core.SecretAfterFirstUnlockThisDeviceOnly
err := s.Set("refresh-token", token)
```

Тесты хранят секреты в памяти, в `app.Secrets`.
