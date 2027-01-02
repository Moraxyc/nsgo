---
title: 本地化
description: 翻译应用的文案，并跟随应用显示的语言。
group: 核心概念
order: 33
---

## 文案

在 `nsgo.yaml` 旁的 `locales/` 中为每种语言放一个 YAML 文件，使用 ICU MessageFormat：

```yaml
greeting: Hello, {name}!
appName:
  message: Hello
  description: The app's name, for translators.
```

`dev`、`build` 和 `test` 会把每条文案生成一个 Go 函数，比如 `locales.Greeting(cx, "Ada")`，它跟随应用语言的变化。`nsgo i18n` 只做这一步。

- 文案可以格式化复数、数字和日期：`{d, date, medium}`。
- `description` 给译者提供说明。
- `appName` 给出应用在各语言中的名称；`NSCameraUsageDescription` 这样的键会翻译对应的权限说明（[系统权限](permissions.md#使用说明)）。

## 语言

`cx.SetLocale("de")` 选择语言，从右到左的语言会翻转布局。`cx.SetLocale("")` 重新跟随系统。

要找出未翻译或被截断的文字，用伪语言运行：

```sh
nsgo dev -lang en-XA
```

任何构建也接受 `--nsgo-lang=en-XA`。

## 应用运行之前

`core.SystemLocale()` 不需要 `Scope` 就能返回用户的区域设置，也就是 `cx.Env().Locale()` 启动时的标签。这样，`main` 里处理的命令行，或启动失败时显示的错误，与窗口使用同一种语言：

```go
func main() {
	if len(os.Args) > 1 {
		fmt.Println(locales.In(core.SystemLocale()).Usage())
		return
	}
	nsgo.Run(app)
}
```

- 它不打开窗口，在从不调用 `nsgo.Run` 的进程里也能用。
- 在 macOS 上，从应用包内运行命令（如 `MyApp.app/Contents/MacOS/myapp`）时，它采用用户在系统设置里为这个应用选的语言。
- 在 Android、HarmonyOS 和小程序上返回空字符串，因为这些平台的运行时在应用运行后才告知区域设置。`In("")` 使用目录的源语言。
- 它不理会 `cx.SetLocale` 和 `--nsgo-lang`；在运行中的应用里请读 `cx.Env().Locale()`。

## 星期、时间与单位

`i18n.Regional(cx)` 给出用户的每周第一天、12 或 24 小时制和单位。日期选择器和时间字段跟随它。`i18n.RegionalOf(lang)` 给出某种语言的默认值，以及构建日历用的月份和星期名称。

## NSGo 自己的文案

NSGo 的组件已经翻译好。对于其他语言，在你的文件里加一个以包路径命名的键，比如 `github.com/nsgo-dev/nsgo/base/locales`，写入它的文案。依赖缺少你的某种语言时 `nsgo` 会警告；在 `nsgo.yaml` 中设置 `i18n: { coverage: off }` 关闭警告。
