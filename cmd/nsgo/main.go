// Command nsgo develops and builds NSGo apps.
//
//	nsgo init  [-template go|module[@version][#name]] [-name N] [-module M] [-list] [dir]
//	                                                      write a new app
//	nsgo dev   [-target T] [-hot-reload=false] [-trace] [-automation] [-plugin P.S=V] [-preview PKG] [flags] [dir] [-- app args]
//	                                                      run the app and rebuild it on changes
//	nsgo mcp   [dev flags] [dir]                         serve MCP on standard input and output to drive the
//	                                                      app nsgo dev -automation runs, started if none does
//	nsgo build [-target all|T,...] [flags] [dir]         build packages for nsgo.yaml's targets or all platforms
//	nsgo fetch -target T,... [-embed] [-download]       list, or download, the pinned files builds for the targets need
//	nsgo serve [-addr host:port] [-header 'Name: value'] [-open] dir
//	                                                      serve a web build on -addr alone, with these headers
//	nsgo test  [-v] [-run R] [-bench R] [-failfast] [-race] [-count N] [-cover] [-junit F] [-trace] [-target T [-fps]] [packages... | dir | entry] [-- go test flags]
//	                                                      run the packages' or app's tests or benchmarks, or a
//	                                                      plugin's entry with the steps of standard input,
//	                                                      headless or on a platform
//	nsgo check [-target T] [-jobs N] [-format human|json] [dir | dir/... ...]
//	                                                      vet the app or package trees, warn on unknown classes and platform capability gaps, and run their plugins' checks
//	nsgo i18n  [-source L] [dir]                         check catalogs and write their Go code
//	nsgo licenses [-target T] [-o FILE] [-overlay DIR] [dir]
//	                                                     write the app's third-party license notices, with -o FILE (or standard output)
//	                                                     and/or -overlay DIR for go build -overlay, for builds without nsgo build
//	nsgo package [-target T] -from DIR [-o FILE] [-exe NAME] [dir]
//	                                                     package an existing .app into a macOS DMG, or a prebuilt directory into a Windows setup or Android APK
//	nsgo shader [-kind auto|kage|wgsl|gpu-wgsl|gpu-kage] [-o file] <file...>
//	                                                      precompile Kage or WGSL shaders to binary IR (.nsgoir)
//	nsgo add    [-dry-run] [-y] [-diff] [-dir D] [-tests=false] name|@registry/name|module[@version][#component] ...
//	                                                      go get libraries or copy declared components once
//	                                                      their plan is shown and confirmed, never moving NSGo
//	                                                      off its releases; -list [@registry] [words...] lists
//	                                                      NSGo's index and configured registries
//	nsgo diff   [-stat] [-exit-code] [name | dir][@version]
//	                                                      show what the app changed in a copied component,
//	                                                      what another version would change, or list copies
//	nsgo remove [-dry-run] [-y] name|@registry/name|module ...
//	                                                      drop libraries the module no longer imports,
//	                                                      through a go mod tidy shown and confirmed first
//	nsgo version                                         print which nsgo runs
//	nsgo doctor                                          show which targets this machine builds and runs
//	nsgo keygen [-hybrid]                                print a key pair for updates, ML-DSA-65 and Ed25519 with -hybrid
//	nsgo sign  [-target T,...] [-dry-run] [dir]          register Apple bundle IDs and capabilities and fetch App Store certificates and profiles
//	nsgo sign updates [-o FILE] [-version V] [-build-number N] [release flags] [TARGET[:KIND]=PACKAGE | MANIFEST ...]
//	                                                      write and sign an update manifest for packages built anywhere
//	nsgo sign feed [-o FILE] [-keep N] MANIFEST[=URL] ...
//	                                                      merge update manifests into a signed feed of several release channels
//	nsgo publish itch -target web,macos_arm64 [dir]
//	                                                      upload built packages to itch.io
//	nsgo publish miniprogram -target minigame_wechat|minigame_douyin|miniprogram_wechat|miniprogram_douyin [-version V] [-desc D] [-preview qr.png | -check] [dir | built project]
//	                                                      preview or upload a built mini game or mini program with WeChat's or Douyin's tool
//	nsgo publish release [-store appstore|play|all] [-plan] [-json] [-submit | -prepare-review] [-track TRACK] [-rollout FRACTION] [dir]
//	                                                      plan, diff and run a resumable multi-store release across App Store Connect and Google Play
//	nsgo publish ios|macos [-group G,...] [-tester E,...] [-testflight FILE] [-listings DIR] [-uses-non-exempt-encryption=B] [-submit=B] [-notify=B] [-dry-run] [-paid] [-session FILE] [-check-role] [-json] <file>
//	                                                      upload a signed IPA or PKG to App Store Connect
//	nsgo publish review [-whats-new locale=file] [-listings DIR] [-platform P] [-version V] [-build B] [-dry-run] [-cancel] [dir]
//	                                                      attach a build, write App Review details and submit (or cancel) an App Store version for review
//	nsgo publish review -resubmit -build B [-listings DIR] [-platform P] [-version V] [-dry-run] [dir]
//	                                                      retry the corrected review item with its original build
//	nsgo publish status [-store appstore|play|all] [-platform P] [-track T] [-watch] [-until C] [-interval D] [-timeout D] [-json] [dir]
//	                                                      show read-only App Store Connect and Google Play release status
//	nsgo publish agreements [status|download|accept] [flags]
//	                                                      check, download or accept Apple Developer Program agreements using a cached web session
//	nsgo publish apple login|status|logout|api-keys [flags]
//	                                                      manage a cached Apple web session and App Store Connect API keys (list, create, revoke, check)
//	nsgo publish apple create [-listings DIR] [-name N] [-bundle-id ID] [-sku SKU] [-primary-locale L] [-platform P] [-version V] [-company-name C] [-access full|limited] [-user ID] [-auto-rename=false] [-dry-run] [dir]
//	                                                      create an App Store Connect app record from nsgo.yaml and store listings via a cached Apple web session (no-op if it already exists)
//	nsgo publish apple ids [-dry-run] [-apple-id EMAIL] [-provider ID] [-developer-team TEAM] [dir]
//	                                                      create missing App Groups, iCloud containers and Services IDs from nsgo.yaml and assign them to Bundle IDs in the Developer Portal
//	nsgo publish appstore release [-platform P] [-version V] [-bundle-id ID] [-app-id ID] [-listings DIR] [dir]
//	                                                      release an approved App Store version held for manual release
//	nsgo publish appstore phased-release status|enable|pause|resume|complete|disable [-platform P] [-version V] [-bundle-id ID] [-app-id ID] [-listings DIR] [dir]
//	                                                      inspect or control an App Store version's phased release
//	nsgo publish games [-store appstore|play|all] [-file FILE] [-dry-run] [-check-role] [-game-id ID] [-app-id ID] [dir | file]
//	                                                      validate and sync Game Center and Google Play Games achievements and leaderboards from YAML
//	nsgo publish sandbox list|update|clear-history|create|delete [flags]
//	                                                      list, update and clear purchase history for App Store sandbox testers via API key, or create/delete them with -web via a cached Apple web session
//	nsgo publish -store appstore|play|microsoft|all [-listings DIR] [-products FILE] [-storekit FILE] [-data-safety FILE] [-app-privacy] [-check-role] [-dry-run] [-platform P] [-version V] [-phased-release] [-track T] [-version-code N] [-flight NAME] [-rollout FRACTION] [-json] [dir | package.msix]
//	                                                      validate and upload store listings and products (and opt-in App Store App Privacy), or submit an MSIX/MSIXBundle to the Microsoft Store
//	nsgo publish -data-safety FILE [-dry-run] [dir]
//	                                                      validate and upload Google Play's Data safety CSV declaration
//	nsgo publish -store appgallery|xiaomi|oppo|vivo|taptap [-android-channel NAME] [-release-notes FILE] [-listings DIR] [-dry-run] [dir | app.apk]
//	                                                      upload a signed channel APK and release notes to Android stores outside Google Play
//	nsgo publish -store steam [-target T,...] [-branch B] [-live] [-preview] [-dry-run] [-version V] [-output DIR] [-desc D] [dir]
//	                                                      write SteamPipe VDFs and upload built Steam depots through steamcmd
//	nsgo publish -target android -track TRACK [-rollout FRACTION] [-release-name NAME] [-in-app-update-priority N] [-symbols FILE|DIR] [-listings DIR] [-data-safety FILE] [-dry-run] [-json] [dir | bundle.aab]
//	                                                      upload an Android App Bundle and commit a Play track release (creating declared closed tracks and syncing testers)
//	nsgo publish -target android -track TRACK -rollout-action increase|halt|resume|complete [-rollout FRACTION] [-dry-run] [-json] [dir]
//	                                                      change a staged release without uploading
//	nsgo publish -target android -internal-sharing [-json] [-dry-run] [dir | bundle.aab]
//	                                                      upload an Android App Bundle to Google Play Internal App Sharing and print its download URL
//	nsgo publish preflight updates [-target TARGETS] [-output DIR] [-name NAME] [-id ID] [-version VERSION] [-build-number N] [-channel direct] [-installers] [-skip-installers SYSTEMS] [-release-channel NAME] [-phased-rollout INTERVAL] [-previous-build BUILD] [-manifest FILE] [-json] [dir]
//	                                                      check a direct release's signed appcasts, update manifest and installers offline
//	nsgo publish preflight [manifest|permissions|signing] [-json] [-scanners NAMES] [-fail-on LEVEL] [-previous FILE] [-target-sdk N] [dir | bundle.aab]
//	                                                      run Google Play preflight checks on an App Bundle offline (or compare Play signing keys)
//	nsgo publish promote -from TRACK -to TRACK [-rollout FRACTION] [-replace-staged] [-listings DIR] [-dry-run] [dir]
//	                                                      promote an existing Google Play release between tracks without uploading
//	nsgo publish vitals -store play|appstore|all [-track TRACK] [-crash-threshold F] [-anr-threshold F] [-watch [-interval D] [-on-breach halt|pause]] [-json] [dir]
//	                                                      read post-release crash and performance metrics, gate on thresholds (exit 7), or watch and halt/pause a rollout
//	nsgo publish reports -store appstore|play -report NAME [-date D] [-output PATH] [-json] [-list] [flags] [dir]
//	                                                      download sales, finance, stats or analytics reports from App Store Connect or Google Play
//	nsgo publish reviews [-store appstore|play|all] [-rating R] [-version V|current] [-territory T] [-language L] [-since D] [-until D] [-unreplied] [-sort S] [-limit N] [-json] [dir]
//	                                                      list customer reviews from App Store Connect and Google Play
//	nsgo publish reviews get -store appstore|play -id ID [-json] [dir]
//	                                                      fetch one customer review by ID
//	nsgo publish reviews reply -store appstore|play -id ID -text TEXT [-dry-run] [-json] [dir]
//	                                                      post or update a developer reply to a review
//	nsgo publish reviews delete-reply (-response ID | -id REVIEW_ID) [-dry-run] [-json] [dir]
//	                                                      delete a developer reply on App Store Connect
//	nsgo X [args]                                        run an extension: the module's go.mod tool X with
//	                                                      go tool, else nsgo-X on PATH
//
// In a module whose go.mod pins nsgo as a tool at another version, nsgo first runs that one, go tool nsgo, with the same arguments; NSGO_NO_DELEGATE=1 turns that off.
//
// dir is the app's directory, holding nsgo.yaml and its main package; it
// defaults to the current directory, and may end in /..., as go's
// patterns do. check also takes a directory without nsgo.yaml, such as a
// library or a module's root, and vets every package under it; several
// paths before its flags are checked together when they share a module,
// and in turn otherwise. Headless,
// test takes Go package patterns relative to the working directory (a
// directory names its own package, /... its tree, none tests ./...); a
// single app directory (with nsgo.yaml), a directory in another Go
// module, a plugin's entry, or a -target run takes that directory or entry.
// Flags replace the nsgo.yaml values they name; -h lists them.
//
// The tools nsgo.yaml's plugins enables, which go.mod declares, join build, dev, check and test (package toolplugin), as nsgo-tsx's does.
//
// Put flags before the path or package patterns; test hands -race, -count and -cover written there to go test. Headless, test forwards go test flags after them, -v, -run, -timeout, -bench, -failfast and -trace there included; a target run accepts only -short, -count, -cpu, -parallel, -failfast and -fullpath there.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
)

func main() {
	// go test runs nsgo test's js/wasm binaries through this, in the package's directory, before any module could have nsgo delegate.
	if len(os.Args) > 1 && os.Args[1] == wasmExecCommand {
		os.Exit(runWasmExec(os.Args[2:]))
	}
	if code, delegated := delegate(context.Background(), os.Args[1:]); delegated {
		os.Exit(code)
	}
	if len(os.Args) < 2 {
		if !interactiveWelcome() {
			usage()
		}
		welcome(stderrWidth(), toolVersion(), regularFile(manifestFileName))
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), shutdownSignals...)
	defer stop()

	var err error
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "dev":
		err = runDevCommand(ctx, args)
	case "mcp":
		err = runMCPCommand(ctx, args)
	case "init":
		err = runInitCommand(ctx, args)
	case "build":
		err = runBuildCommand(ctx, args)
	case "fetch":
		err = runFetchCommand(ctx, args)
	case "serve":
		err = runServeCommand(ctx, args)
	case "test":
		err = runTestCommand(ctx, args)
	case "check":
		err = runCheckCommand(ctx, args)
	case "i18n":
		err = runI18nCommand(ctx, args)
	case "licenses":
		err = runLicensesCommand(ctx, args)
	case "package":
		err = runPackageCommand(ctx, args)
	case "shader":
		err = runShaderCommand(ctx, args)
	case "add":
		err = runAddCommand(ctx, args)
	case "diff":
		err = runDiffCommand(ctx, args)
	case "remove":
		err = runRemoveCommand(ctx, args)
	case "version":
		err = runVersionCommand(ctx, args)
	case "doctor":
		err = runDoctorCommand(ctx, args)
	case "keygen":
		err = runKeygenCommand(ctx, args)
	case "sign":
		err = runSign(ctx, args)
	case "publish":
		err = runPublishCommand(ctx, args)
	default:
		var code int
		var found bool
		if code, found, err = runExtension(ctx, cmd, args); found && err == nil {
			os.Exit(code)
		}
		if err == nil && slices.Contains(tsxCommands, cmd) {
			err = fmt.Errorf("%s is nsgo-tsx's command now: run nsgo tsx %s in a module whose go.mod declares github.com/nsgo-dev/nsgo-tsx/cmd/nsgo-tsx as a tool", cmd, cmd)
		}
		if err == nil {
			usage()
		}
	}
	if err != nil && ctx.Err() == nil {
		if ec, ok := errors.AsType[*exitCodeError](err); ok {
			if !ec.silent {
				report(err)
			}
			if ec.code != 0 {
				os.Exit(ec.code)
			}
			os.Exit(1)
		}
		report(err)
		os.Exit(1)
	}
}

func runDevCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("dev", flag.ExitOnError)
	f := bindDevFlags(fs)
	preview := fs.String("preview", "", "preview an importable Go component package from this `directory`")
	args, appArgs := splitAppArgs(args)
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	if *preview != "" {
		if appArgs != nil {
			return errors.New("dev: -preview takes no app arguments after --")
		}
		return devPreview(ctx, f, *preview, fs.Arg(0))
	}
	p, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	if err := f.apply(p); err != nil {
		return err
	}
	opts := f.options()
	opts.appArgs = appArgs
	if err := checkDevAppArgs(p, opts); err != nil {
		return err
	}
	return dev(ctx, p, opts)
}

func runMCPCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	f := bindDevFlags(fs)
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	p, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	if err := f.apply(p); err != nil {
		return err
	}
	return serveMCP(ctx, p, args)
}

func runInitCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	name := fs.String("name", "", "the app's name (default: the directory's)")
	module := fs.String("module", "", "write a go.mod for this module path (default outside a module: the app's slug)")
	kind := fs.String("template", "go", templateFlagUsage())
	list := fs.Bool("list", false, "list available templates")
	if err := parseCommand(fs, args, 2); err != nil {
		return err
	}
	if *list {
		if fs.NArg() > 0 || *name != "" || *module != "" {
			return errors.New("init: -list takes only -template")
		}
		return listInitTemplates(ctx, os.Stdout, *kind)
	}
	// One argument is the directory; two are the template and the directory.
	dir := fs.Arg(0)
	if fs.NArg() == 2 {
		templateSet := false
		fs.Visit(func(f *flag.Flag) { templateSet = templateSet || f.Name == "template" })
		if templateSet {
			return errors.New("init: name the template as the first argument or with -template, not both")
		}
		*kind, dir = fs.Arg(0), fs.Arg(1)
	}
	if dir == "" {
		dir = "."
	}
	return initApp(ctx, dir, *name, *module, *kind)
}

func runBuildCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("build", flag.ExitOnError)
	f := bindBuildFlags(fs)
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	p, err := load(fs.Arg(0))
	if err != nil {
		return err
	}
	if err := f.apply(p); err != nil {
		return err
	}
	return buildAll(ctx, p)
}

func runFetchCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ExitOnError)
	target := fs.String("target", "", "list the pinned files builds for these comma-separated `targets` download")
	embed := fs.Bool("embed", false, "list those of build -embed's frameworks and libraries")
	download := fs.Bool("download", false, "download them too, into $NSGO_DOWNLOADS_DIR or the user's cache")
	if err := parseCommand(fs, args, 0); err != nil {
		return err
	}
	return fetchPins(ctx, os.Stdout, *target, *embed, *download)
}

func runTestCommand(ctx context.Context, args []string) error {
	o := testOptions{}
	fs := testFlagSet(&o)
	if err := parseCommand(fs, args, -1); err != nil {
		return err
	}
	paths, forwarded := splitTestArgs(fs.Args())
	o.args = append(o.goFlags, forwarded...)
	// A headless run takes Go package patterns relative to cwd, so a shard
	// of the suite names exactly the packages it tests; a -target run, an
	// app directory, another Go module's directory, or a plugin's entry,
	// such as a TSX app's App.tsx, loads that directory or entry whole.
	dir := ""
	switch {
	case len(paths) == 0:
	case len(paths) == 1 && o.target != "" && !isTreePattern(paths[0]):
		dir = paths[0]
	case len(paths) == 1 && o.target == "" && testsOwnDir(paths[0]):
		dir = paths[0]
	default:
		o.patterns = paths
	}
	p, err := loadForTest(dir, os.Stdin)
	if err != nil {
		return err
	}
	return runTests(ctx, p, o)
}

func runCheckCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	target := fs.String("target", "", "vet for these comma-separated `targets` instead of the host (all for available Go/Xcode targets; a bare OS such as windows vets both its architectures)")
	jobs := fs.Int("jobs", 0, "vet up to `n` targets at once, splitting the CPUs' compile workers among them (default: half the CPUs)")
	format := fs.String("format", "human", "output format: `human` (default) or `json` (one JSON document on stdout)")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: %s check [flags] [dir | dir/... ...]\n\nChecks each path's directory tree, or dir/... tree, vetting all its packages (default the current directory). Several paths in one module are checked together; paths in different modules in turn.\n\n", nsgoCommand())
		fs.PrintDefaults()
	}
	paths, err := parseCheckPaths(fs, args)
	if err != nil {
		return err
	}
	fmtMode, err := parseCheckFormat(*format)
	if err != nil {
		return err
	}
	if fmtMode == "json" {
		col := newCheckCollector()
		stopCapture := beginWarningCapture()
		ctx = withCheckCollector(ctx, col)
		if len(paths) == 1 {
			if dir := treeOf(paths[0]); dir != "" {
				col.setRoot(dir)
			}
		} else if wd, wdErr := os.Getwd(); wdErr == nil {
			col.setRoot(wd)
		}
		checkErr := checkPaths(ctx, paths, *target, *jobs)
		warnings := stopCapture()
		rep, writeErr := col.writeJSON(os.Stdout, warnings, checkErr)
		if writeErr != nil {
			return writeErr
		}
		if !rep.OK {
			return &exitCodeError{code: 1, silent: true}
		}
		return nil
	}
	return checkPaths(ctx, paths, *target, *jobs)
}

func runI18nCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("i18n", flag.ExitOnError)
	source := fs.String("source", "", "the `language` a library's catalogs are written in (default: as their code says, else en)")
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	if _, statErr := os.Stat(filepath.Join(dir, manifestFileName)); statErr == nil {
		p, err := load(dir)
		if err != nil {
			return err
		}
		return p.prepareCatalogs(ctx, false, ".")
	}
	return generateCatalog(ctx, dir, *source)
}

func runLicensesCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("licenses", flag.ExitOnError)
	var o licensesOptions
	fs.StringVar(&o.target, "target", "", "collect notices for this `target`, as build names it (default: the desktop target GOOS and GOARCH name)")
	fs.StringVar(&o.out, "o", "", "write the notices text to this `file` (default: standard output, unless -overlay is given)")
	fs.StringVar(&o.overlayDir, "overlay", "", "write zz_nsgo_notices.go and overlay.json into this `directory`, outside the app package, for go build -overlay")
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	return licensesCommand(ctx, dir, o, os.Stdout)
}

func runPackageCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("package", flag.ExitOnError)
	o := bindPackageFlags(fs)
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	dir := fs.Arg(0)
	if dir == "" {
		dir = "."
	}
	_, err := packageCommand(ctx, dir, o)
	return err
}

func runShaderCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("shader", flag.ExitOnError)
	kind := fs.String("kind", "auto", "shader kind: auto, kage, wgsl, gpu-wgsl, or gpu-kage")
	out := fs.String("o", "", "output `.nsgoir` file (single input only; default replaces extension with .nsgoir)")
	if err := parseCommand(fs, args, -1); err != nil {
		return err
	}
	return compileShaderCommand(*kind, *out, fs.Args())
}

func runAddCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	var o addOptions
	fs.BoolVar(&o.dryRun, "dry-run", false, "print the plan and write nothing")
	fs.BoolVar(&o.yes, "y", false, "apply the plan without asking")
	fs.BoolVar(&o.list, "list", false, "list libraries and components from NSGo's index and configured registries, filtered by optional @registry or words")
	fs.BoolVar(&o.diff, "diff", false, "print every copied component file in full")
	fs.StringVar(&o.dir, "dir", "", "destination `directory` for the copied component, ending in its package name")
	tests := fs.Bool("tests", true, "copy a component's _test.go files and testdata/")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "tests" {
			o.testsSet = true
		}
	})
	o.skipTests = !*tests
	var ask func(context.Context) (bool, error)
	if stdinIsTerminal() {
		ask = askToApply
	}
	err := addModules(ctx, o, fs.Args(), os.Stdout, ask)
	exitOnInterrupt(ctx, err)
	return err
}

func runDiffCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("diff", flag.ExitOnError)
	var o diffOptions
	fs.BoolVar(&o.stat, "stat", false, "print changed lines per file")
	fs.BoolVar(&o.exitCode, "exit-code", false, "exit with status 1 when there are differences")
	if err := parseCommand(fs, args, 1); err != nil {
		return err
	}
	changed, err := diffCommand(ctx, o, fs.Arg(0), os.Stdout, os.Stderr)
	if err == nil && o.exitCode && changed {
		os.Exit(1)
	}
	return err
}

func runRemoveCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("remove", flag.ExitOnError)
	var o removeOptions
	fs.BoolVar(&o.dryRun, "dry-run", false, "print the plan and write nothing")
	fs.BoolVar(&o.yes, "y", false, "apply the plan without asking")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var ask func(context.Context) (bool, error)
	if stdinIsTerminal() {
		ask = askToApplyRemove
	}
	err := removeModules(ctx, o, fs.Args(), os.Stdout, ask)
	exitOnInterrupt(ctx, err)
	return err
}

func runVersionCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("version", flag.ExitOnError)
	if err := parseCommand(fs, args, 0); err != nil {
		return err
	}
	printVersion(ctx)
	return nil
}

func runDoctorCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	if err := parseCommand(fs, args, 0); err != nil {
		return err
	}
	return doctor(ctx)
}

func runKeygenCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	hybrid := fs.Bool("hybrid", false, "print a hybrid ML-DSA-65 and Ed25519 key pair, whose update manifests verify only when both signatures do")
	if err := parseCommand(fs, args, 0); err != nil {
		return err
	}
	return keygen(*hybrid)
}

// signSubcommands maps sign's named subcommands to the functions that write an update manifest or feed to standard output.
var signSubcommands = map[string]func([]string, io.Writer) error{
	"updates": signUpdates,
	"feed":    signFeed,
}

func runSign(ctx context.Context, args []string) error {
	if len(args) > 0 {
		if run, ok := signSubcommands[args[0]]; ok {
			return run(args[1:], os.Stdout)
		}
	}
	return runSignCommand(ctx, args)
}

// publishSubcommands maps publish's named subcommands to the functions that run them; any other argument goes to runStorePublish.
var publishSubcommands = map[string]func(context.Context, []string) error{
	"itch":        publishItch,
	"miniprogram": publishMiniProgram,
	"games":       publishGamesCommand,
	"review":      publishAppStoreReview,
	"reviews":     publishReviews,
	"vitals":      publishVitalsCommand,
	"status":      publishStatus,
	"appstore":    publishAppStore,
	"agreements":  publishAgreements,
	"preflight":   publishPreflight,
	"promote":     publishPlayPromoteCmd,
	"reports":     publishReports,
	"apple":       publishAppleWeb,
	"sandbox":     publishSandbox,
	"release":     publishRelease,
}

func runPublishCommand(ctx context.Context, args []string) error {
	if len(args) > 0 {
		if run, ok := publishSubcommands[args[0]]; ok {
			return run(ctx, args[1:])
		}
	}
	code, err := runStorePublish(ctx, args, os.Stdout)
	if err != nil && ctx.Err() == nil {
		report(err)
		os.Exit(code)
	}
	return nil
}

// exitOnInterrupt reports an interrupted add or remove and exits 130. Its status tells a script whether go.mod and go.sum may have changed.
func exitOnInterrupt(ctx context.Context, err error) {
	if err != nil && ctx.Err() != nil {
		report(err)
		os.Exit(130)
	}
}

// tsxCommands are the commands nsgo once ran for signed TSX packages, which nsgo-tsx's plugin runs as nsgo tsx's.
var tsxCommands = []string{"certify", "verify", "revoke"}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  nsgo init  [-template go|module[@version][#name]] [-name N] [-module M] [-list] [dir]
  nsgo dev   [-target native|web|ios|ios_simulator|tvos|tvos_simulator|android] [-android-host] [-hot-reload=false] [-release] [-trace] [-profile cpu|heap|trace] [-automation] [-fps] [-lang L] [-device D] [-port N] [-open=false] [dir]
  nsgo mcp   [dev flags] [dir]
  nsgo build [-target all|macos_arm64,windows_x64,linux_x64,ios,web,...] [-output DIR] [-open] [-fps] [-run [-device D]] [dir]
  nsgo fetch -target all|T,... [-embed] [-download]
  nsgo serve [-addr host:port] [-header 'Name: value' ...] [-open] dir
  nsgo test  [-v] [-run REGEXP] [-bench REGEXP] [-failfast] [-race] [-count N] [-cover] [-junit FILE] [-trace] [-target macos|windows|linux|web|ios_simulator|tvos_simulator|android [-fps]] [packages... | dir | entry < steps] [-- go test flags]
  nsgo check [-target all|macos_arm64,windows_x64,linux_x64,ios,web,...] [dir | dir/... ...]
  nsgo i18n  [-source L] [dir]
  nsgo licenses [-target T] [-o FILE] [-overlay DIR] [dir]
  nsgo package [-target T] -from DIR [-o FILE] [-exe NAME] [dir]
  nsgo shader [-kind auto|kage|wgsl|gpu-wgsl|gpu-kage] [-o file] <file...>
  nsgo add    [-dry-run] [-y] [-diff] [-dir D] [-tests=false] name|@registry/name|module[@version][#component] ...
  nsgo add    -list [@registry] [words...]
  nsgo diff   [-stat] [-exit-code] [name | dir][@version]
  nsgo remove [-dry-run] [-y] name|@registry/name|module ...
  nsgo doctor
  nsgo version
  nsgo keygen [-hybrid]
  nsgo sign  [-target ios,tvos,watchos,macos] [-dry-run] [dir]
  nsgo sign updates [-o FILE] [-version V] [-build-number N] [-name N] [-page URL] [-release-channel C] [-phased-rollout D] [-release-notes FILE] [-published TIME] [TARGET[:KIND]=PACKAGE | MANIFEST ...]
  nsgo sign feed [-o FILE] [-keep N] MANIFEST[=URL] ...
  nsgo publish itch -target web,macos_arm64 [dir]
  nsgo publish miniprogram -target minigame_wechat|minigame_douyin|miniprogram_wechat|miniprogram_douyin [-version V] [-desc D] [-preview qr.png | -check] [dir | built project]
  nsgo publish release [-store appstore|play|all] [-plan] [-json] [-submit | -prepare-review] [-track TRACK] [-rollout FRACTION] [dir]
  nsgo publish -store appstore|play|microsoft|all [-listings DIR] [-products FILE] [-storekit FILE] [-data-safety FILE] [-app-privacy] [-check-role] [-dry-run] [-platform P] [-version V] [-phased-release] [-track T] [-version-code N] [-flight NAME] [-rollout FRACTION] [-json] [dir | package.msix]
  nsgo publish -data-safety FILE [-dry-run] [dir]
  nsgo publish -store appgallery|xiaomi|oppo|vivo|taptap [-android-channel NAME] [-release-notes FILE] [-listings DIR] [-dry-run] [dir | app.apk]
  nsgo publish games [-store appstore|play|all] [-file FILE] [-dry-run] [-check-role] [-game-id ID] [-app-id ID] [dir | file]
  nsgo publish apple login|status|logout [-apple-id EMAIL] [-provider ID] [-two-factor-code-command CMD]
  nsgo publish apple api-keys list|create|revoke|check [flags]
  nsgo publish apple create [-listings DIR] [-name N] [-bundle-id ID] [-sku SKU] [-primary-locale L] [-platform P] [-version V] [-company-name C] [-access full|limited] [-user ID] [-auto-rename=false] [-dry-run] [dir]
  nsgo publish apple ids [-dry-run] [-apple-id EMAIL] [-provider ID] [-developer-team TEAM] [dir]
  nsgo publish sandbox list|update|clear-history|create|delete [flags]
  nsgo publish -store steam [-target T,...] [-branch B] [-live] [-preview] [-dry-run] [-version V] [-output DIR] [-desc D] [dir]
  nsgo publish ios|macos [-group G,...] [-tester E,...] [-testflight FILE] [-listings DIR] [-uses-non-exempt-encryption=B] [-submit=B] [-notify=B] [-dry-run] [-paid] [-session FILE] [-check-role] [-json] <file>
  nsgo publish review -resubmit -build B [-listings DIR] [-platform P] [-version V] [-dry-run] [dir]
  nsgo publish status [-store appstore|play|all] [-platform P] [-track T] [-watch] [-until C] [-interval D] [-timeout D] [-json] [dir]
  nsgo publish review [-whats-new locale=file] [-listings DIR] [-platform P] [-version V] [-build B] [-dry-run] [-cancel] [dir]
  nsgo publish agreements [status] [-team ID] [-session FILE] [-paid] [dir]
  nsgo publish agreements download -id ID -out FILE [-overwrite] [-team ID] [-session FILE]
  nsgo publish agreements accept -id ID [-id ID ...] -confirm [-team ID] [-session FILE]
  nsgo publish appstore release [-platform P] [-version V] [-bundle-id ID] [-app-id ID] [-listings DIR] [dir]
  nsgo publish appstore phased-release status|enable|pause|resume|complete|disable [-platform P] [-version V] [-bundle-id ID] [-app-id ID] [-listings DIR] [dir]
  nsgo publish -target android -track TRACK [-rollout FRACTION] [-release-name NAME] [-in-app-update-priority N] [-symbols FILE|DIR] [-listings DIR] [-data-safety FILE] [-dry-run] [-json] [dir | bundle.aab]
  nsgo publish -target android -track TRACK -rollout-action increase|halt|resume|complete [-rollout FRACTION] [-dry-run] [-json] [dir]
  nsgo publish -target android -internal-sharing [-json] [-dry-run] [dir | bundle.aab]
  nsgo publish preflight updates [-target TARGETS] [-output DIR] [-name NAME] [-id ID] [-version VERSION] [-build-number N] [-channel direct] [-installers] [-skip-installers SYSTEMS] [-release-channel NAME] [-phased-rollout INTERVAL] [-previous-build BUILD] [-manifest FILE] [-json] [dir]
  nsgo publish preflight [manifest|permissions|signing] [-json] [-scanners NAMES] [-fail-on LEVEL] [-previous FILE] [-target-sdk N] [dir | bundle.aab]
  nsgo publish promote -from TRACK -to TRACK [-rollout FRACTION] [-replace-staged] [-listings DIR] [-dry-run] [dir]
  nsgo publish reviews [-store appstore|play|all] [-rating R] [-version V|current] [-territory T] [-language L] [-since D] [-until D] [-unreplied] [-sort S] [-limit N] [-json] [dir]
  nsgo publish reviews get|reply|delete-reply [flags] [dir]
  nsgo publish vitals -store play|appstore|all [-track TRACK] [-crash-threshold F] [-anr-threshold F] [-watch [-interval D] [-on-breach halt|pause]] [-json] [dir]
  nsgo publish reports -store appstore|play -report NAME [-date D] [-output PATH] [-json] [-list] [flags] [dir]
  Google Play commits also take -changes-not-sent-for-review; store publish commands take -json and exit 0-7.

dev and build take -name, -id and -version, which replace nsgo.yaml's
values, and -plugin name.setting=value, which sets a plugin's, and -h
lists every flag. Put NSGo flags before the path or
package patterns. After --, headless tests accept go test flags; target
tests accept -short, -count, -cpu, -parallel, -failfast and -fullpath.

add is go get after a plan: it shows what go.mod and go.sum would
get, refuses to move NSGo off its releases, and asks before writing;
remove refuses libraries the module still imports and plans go mod tidy
on copies of go.mod and go.sum without lowering another module. In both,
-y applies without asking, and without a terminal nothing is written
unless -y is given. A module that pins an nsgo from before add or remove
is told which release to get instead.

Any other command X runs the module's go.mod tool X with go tool, else
nsgo-X on PATH. In a module that pins nsgo at another version, its own
nsgo runs instead.`)
	if found := listExtensions(context.Background()); len(found) > 0 {
		width := 0
		for _, ext := range found {
			width = max(width, len(ext.Name))
		}
		fmt.Fprintln(os.Stderr, "\nextensions:")
		for _, ext := range found {
			fmt.Fprintf(os.Stderr, "  nsgo %-*s  %s\n", width, ext.Name, ext.source())
		}
	}
	os.Exit(2)
}
