---
title: App stores
description: Build store packages, publish to Google Play and App Store Connect, write listings, and ship asset packs and Steam depots.
group: Build and release
order: 85
---

## Store packages

`-channel store` (or `updates.channel: store`) builds packages for the stores, which handle updates, instead of installers:

| Target | Package |
| --- | --- |
| macOS | A sandboxed `.pkg` for the Mac App Store |
| Windows | An `.msix` for the Microsoft Store, which signs it |
| Linux | A `.flatpak`, plus a manifest for Flathub |
| Android | An `.aab` App Bundle for Google Play, signed with your upload key |

Each store needs a few settings:

```yaml
macos:
  category: public.app-category.productivity  # LSApplicationCategoryType, which the Mac App Store requires
  # entitlements: { com.apple.security.files.downloads.read-write: true }  # beyond the network, the files the user picks and what apple.info explains
windows:
  store:                               # as Partner Center's Product identity lists them
    app_id: 9NBLGGH4R315               # Partner Center Store ID for nsgo publish -store microsoft
    identity: 12345Example.Hello
    publisher: CN=00000000-0000-0000-0000-000000000000
    publisher_name: Example
  # device_capabilities: [microphone, webcam]  # the devices the app uses, which Windows asks the user for
linux:
  summary: Says hello                  # one line for software centers
  license: MIT                         # an SPDX expression; LicenseRef-proprietary by default
  # flatpak_runtime: "51"              # GNOME's runtime version
android:
  target_sdk: 36                       # the targetSdkVersion Google Play requires
sign:
  macos_profile: assets/MacAppStore.provisionprofile  # the Mac App Store's profile
  # installer: "3rd Party Mac Developer Installer: Example (ABCDE12345)"  # by default the keychain's of the profile's team
```

- Google Play requires API 36, the default.
- Sign the Mac package with `sign.macos_profile`. With widgets, add a macOS `sign.widgets_profile` sharing `apple.app_group`.
- `-target macos` writes one universal `.pkg`; `-target android_arm64,android_x64` one universal `.aab`.
- MSIX packaging validates `windows.store.identity` (3–50 ASCII letters, digits, `.` or `-`, without Windows reserved package names), `windows.store.publisher`, URL schemes (2–39 lowercase characters, excluding Windows-reserved protocols), and packaged file names against Windows reserved device names; multi-part (such as `tar.gz`), over-63-character, or duplicate `file_types` extensions are omitted from the MSIX manifest with a warning while remaining on other targets.
- Publish the `.msix` to the Microsoft Store, the `.aab` to Google Play, and the `.ipa`/`.pkg` to App Store Connect as below. Submit `flatpak/<id>.yml` to Flathub.

## Publish to the Microsoft Store

Associate an Azure AD app in Partner Center, set `windows.store.app_id` (or `NSGO_MICROSOFT_APP_ID`), and pass `NSGO_MICROSOFT_TENANT_ID`, `NSGO_MICROSOFT_CLIENT_ID` and `NSGO_MICROSOFT_CLIENT_SECRET`:

```sh
nsgo build -target windows -channel store
nsgo publish -store microsoft -dry-run                  # print the submission diff without committing
nsgo publish -store microsoft                           # clone, upload MSIX and listings, commit and poll certification
nsgo publish -store microsoft -rollout 0.25             # gradual rollout to 25% of users
nsgo publish -store microsoft -flight beta              # publish to a package flight
```

- Pass a project directory to upload the built `.msix` files in `dist/releases/`, or pass an explicit `.msix` or `.msixbundle` file.
- `-flight <name>` submits to a Partner Center package flight by friendly name or flight ID (cannot be combined with `-rollout`).
- `-rollout <fraction>` sets a gradual rollout percentage (`0.1` for 10%); omit it for 100%.
- App submissions also update Microsoft Store listings from `store/` (or `-listings DIR`) when present. Repeated runs with the same package and metadata make no changes.

## One-command store release

`nsgo publish release` runs preflight checks, diffs remote store state, uploads packages, syncs changed metadata and media, attaches builds, and starts review submission or a Google Play rollout across both stores in one resumable command:

```yaml
store:
  dir: store
  app_store:
    platform: ios
    submit: true
  google_play:
    track: production
    rollout: 0.1
    release_name: "1.4"
    in_app_update_priority: 3
```

```sh
nsgo publish release -plan                  # inspect every pending change across both stores without writing
nsgo publish release -plan -json            # machine-readable release plan
nsgo publish release                        # apply pending changes; re-running resumes after a failure
nsgo publish release -store play -rollout 0.5
```

- Preflight validates listings, compliance keys, and built packages before any store write.
- Every step is idempotent: already-uploaded builds and version codes are reused, unchanged metadata and media are skipped, and an existing App Store review submission is reported rather than duplicated.
- Completed steps are checkpointed in `.nsgo/publish-release.json` (override with `-state`, or pass `-fresh` to ignore a saved checkpoint).

## Publish to Google Play

Create the app once in Play Console — Google Play has no public API to create a store app (only the Custom App Publishing API for private Managed Google Play apps) — and give a service account release access ([setup](https://developers.google.com/android-publisher/getting_started)), then:

```sh
nsgo build -target android -channel store
nsgo publish -target android -track internal
```

- Credentials come from `NSGO_PLAY_SERVICE_ACCOUNT`, a key file or its JSON, else Google's Application Default Credentials, such as Workload Identity Federation in CI.
- `-track` is `internal`, `production` or a closed test.
- `-rollout 0.1` starts a staged rollout:

```sh
nsgo publish -target android -track production -rollout 0.1 \
  -release-name "1.4" -in-app-update-priority 3
```

Manage the rollout later without uploading again:

```sh
nsgo publish -target android -track production -rollout-action increase -rollout 0.25
nsgo publish -target android -track production -rollout-action halt
nsgo publish -target android -track production -rollout-action resume
nsgo publish -target android -track production -rollout-action complete
```

Promote an existing release between tracks in one edit without uploading again:

```sh
nsgo publish promote -from internal -to production -rollout 0.1
nsgo publish promote -from internal -to production -rollout 0.1 -listings store
nsgo publish promote -from internal -to production -rollout 0.1 -replace-staged
nsgo publish promote -from internal -to production -rollout 0.1 -dry-run
```

Promotion copies the source track's active release (its version codes, release notes, name and in-app update priority) to the target track, or substitutes localized notes from `-listings`. It refuses before committing when the source track has no active release, when the target already holds that version code, or when the target holds a staged rollout without `-replace-staged`.

Google Play has no API to check developer agreements or payment setup: review the Developer Distribution Agreement under **Account details** and **Policy status** in Play Console, and check the merchant account for paid apps and in-app purchases under **Setup > Payments profile** in Play Console (and the Google Payments Center).

### Track testers and closed tracks

Declare Google Groups per track under `google_play.testers` in `store/listing.yaml`:

```yaml
version: 1
google_play:
  testers:
    internal:
      - qa-team@googlegroups.com
    closed-beta:
      - beta-testers@googlegroups.com
```

When `nsgo publish -target android -track closed-beta` runs, it creates the custom closed testing track (`CLOSED_TESTING`) if it does not yet exist and updates its Google Groups in the same edit as the release. Subsequent runs make no tester write when the groups already match. Pass `-dry-run` to validate the bundle, release notes and tester declarations without reading credentials or uploading.

### Internal App Sharing

Upload a built `.aab` to Internal App Sharing to get a Play download link without assigning a track or raising the version code:

```sh
nsgo publish -target android -internal-sharing
nsgo publish -target android -internal-sharing -json path/to/app.aab
```

The command prints the download URL to standard output (`-json` writes `packageName`, `versionCode`, `downloadUrl`, `sha256` and `certificateFingerprint`). Add `-dry-run` to validate the bundle without uploading.

### Google Play preflight

Every `nsgo publish -target android` upload runs offline preflight checks on the `.aab` before contacting Google Play, refusing errors and printing warnings. Run the checks standalone:

```sh
nsgo publish preflight [dir | bundle.aab]                  # manifest, native libs (16 KB alignment, 64-bit), permissions, policy, signing
nsgo publish preflight -json [dir | bundle.aab]            # machine-readable JSON findings on stdout
nsgo publish preflight manifest [dir | bundle.aab]         # manifest scanner only
nsgo publish preflight permissions [dir | bundle.aab]      # restricted and sensitive permissions only
nsgo publish preflight -previous prev.aab [dir | bundle.aab]  # also compare the upload signing certificate offline
nsgo publish preflight signing [dir | bundle.aab]          # compare Play signing certificates of the two latest releases (requires Play credentials)
```

To acknowledge an expected finding with a reason, list its rule ID under `compliance.google_play.acknowledged` in `nsgo.yaml`:

```yaml
compliance:
  google_play:
    data_safety: true
    acknowledged:
      restricted-read_media_images: "Approved gallery access declaration in Play Console"
```

## Android channel APKs and stores outside Google Play

Stores outside Google Play (AppGallery, Xiaomi, OPPO, vivo, TapTap) take signed APKs instead of App Bundles. Declare per-store channels under `android.channels` in `nsgo.yaml`:

```yaml
android:
  channels:
    appgallery:
      app_id: "100123456"      # optional; looked up by package name when omitted
    xiaomi:
      min_sdk: 29              # optional per-channel minSdkVersion, at least android.min_sdk (28 by default)
      exclude_resources: [play-only/]
    oppo: {}
    vivo: {}
    taptap: {}
```

Build one signed APK per channel:

```sh
nsgo build -target android_arm64 -channel store -android-channel all
nsgo build -target android_arm64 -channel store -android-channel appgallery,xiaomi
```

- Channels without manifest or resource overrides are stamped directly into the APK Signature Scheme v2 Signing Block without re-signing; channels with `min_sdk`, `target_sdk` or `exclude_resources` overrides are packaged and signed individually.
- At run time, `mobile.InstallChannel(cx)` returns the stamped channel name (`""` for unstamped builds and on other platforms).
- Release files land in `dist/releases/` as `<slug>-<version>-android-arm64-<channel>.apk` (with `.sha256`).

Upload channel APKs and release notes:

```sh
nsgo publish -store appgallery,xiaomi,oppo,vivo,taptap -dry-run
nsgo publish -store appgallery
nsgo publish -store appgallery -release-notes notes.md -changes-not-sent-for-review
nsgo publish -store xiaomi path/to/app-xiaomi.apk
```

- `-dry-run` validates the APK, channel stamp, package ID and release notes before reading credentials or making network calls.
- Release notes come from `-release-notes FILE`, else `store/<locale>/release_notes.md` (or `listing.yaml`) when present.
- `-android-channel NAME` overrides the channel name when it differs from `-store`.
- TapTap has no public APK publishing API; `nsgo publish -store taptap` validates the APK and reports manual upload with the file path and TapTap Developer Center URL.

| Store | Credentials (environment) | Behavior |
| --- | --- | --- |
| `appgallery` | `NSGO_APPGALLERY_CLIENT_ID`, `NSGO_APPGALLERY_CLIENT_SECRET` (optional `NSGO_APPGALLERY_APP_ID`) | Uploads APK, updates localized release notes, submits for review (`-changes-not-sent-for-review` saves a draft) |
| `xiaomi` | `NSGO_XIAOMI_USER`, `NSGO_XIAOMI_PASSWORD`, `NSGO_XIAOMI_PUBLIC_KEY` | Uploads signed push request with APK and release notes for review |
| `oppo` | `NSGO_OPPO_CLIENT_ID`, `NSGO_OPPO_CLIENT_SECRET` | Uploads APK and submits update for review |
| `vivo` | `NSGO_VIVO_ACCESS_KEY`, `NSGO_VIVO_ACCESS_SECRET` | Uploads APK and submits update for review |
| `taptap` | None | Reports manual upload with the signed APK path |
`nsgo build -target android -channel store` writes a matching `-symbols.zip` beside the `.aab` with unstripped `.so` binaries carrying the same GNU build ID, and `nsgo publish -target android` uploads native debug symbols (`nativeCode`) in the same edit (falling back to the bundle's `.so` files, or an explicit `-symbols` `.zip` or ABI directory).

## Post-release vitals and watch mode

Read crash rates, performance metrics, diagnostic signatures and TestFlight feedback after a release starts rolling out:

```sh
nsgo publish vitals -store play -track production -crash-threshold 0.02 -anr-threshold 0.01
nsgo publish vitals -store appstore -max-crashes 5 -max-regressions 0 -json
```

Set default thresholds in `nsgo.yaml` under `store.vitals` (rates are fractions in `[0, 1)`):

```yaml
store:
  vitals:
    crash_rate: 0.02
    anr_rate: 0.01
    max_crashes: 5
    max_regressions: 0
```

- When any metric exceeds its threshold, `nsgo publish vitals` exits with status `7` so CI can gate the next rollout step.
- Add `-watch` (with `-interval`, default `5m`, and optional `-max-rounds`) to poll continuously. Add `-on-breach halt` (Google Play) or `-on-breach pause` (App Store) to halt a staged Play rollout or pause an active App Store phased release automatically on breach; without `-on-breach`, watch mode never mutates store state.
- Google Play vitals use the same credentials with the `playdeveloperreporting` scope; App Store vitals use the App Store Connect API key (`perfPowerMetrics`, `diagnosticSignatures` and TestFlight beta feedback).

## Store listings

Keep titles, descriptions, release notes and screenshots in the repository, under `store/`:

```text
store/
  listing.yaml              # version: 1, default_locale, app_store (including release_type) and google_play settings
  review.yaml               # optional version: 1 App Review contact, notes, attachments and demo_account_required
  data_safety.csv           # Google Play Data safety CSV export (optional)
  app_store/
    declarations.yaml       # version: 1, optional App Store age_rating, content_rights, encryption, eula
    pricing.yaml            # version: 1, optional App Store availability, price schedule and pre-orders
  en-US/
    listing.yaml            # version: 1, title, subtitle, short_description, keywords, URLs, media
    description.md          # full description (optional file in place of YAML description)
    release_notes.md        # what's new (optional file in place of YAML release_notes)
    what_to_test.md         # TestFlight What to Test notes (optional file in place of YAML what_to_test)
    beta_description.md     # TestFlight beta app description (optional file in place of YAML beta_description)
    promotional_text.md     # App Store promotional text (optional file)
    screenshots/
  zh-Hans/
    listing.yaml
    description.md
    release_notes.md
    screenshots/
```

```sh
nsgo publish -store all -dry-run                  # validate lengths, locales, media, declarations and Data safety CSV (diffs live App Store declarations when credentials are set)
nsgo publish -store appstore,play                 # validate and upload to App Store Connect and Google Play
nsgo publish -store play -track production -version-code 10400
nsgo publish -data-safety store/data_safety.csv   # validate and upload only Google Play's Data safety CSV
```

`-dry-run` validates lengths, locales, media (dimensions, orientation, format, color space, alpha channels where refused, and preview duration, frame rate and file size), declarations and Google Play's Data safety CSV and prints the per-set media plan without writing; when store credentials are set, it diffs against live declarations and remote media checksums read-only. Real uploads compare checksums (App Store `sourceFileChecksum` MD5, Google Play `sha256`), skipping unchanged media, uploading only new or changed files, deleting removed ones, and preserving set order. App Store Connect uses `NSGO_APP_STORE_KEY`, `NSGO_APP_STORE_KEY_ID` and `NSGO_APP_STORE_ISSUER`, or the notarization key.

### Google Play Data safety

Export your Data safety answers as CSV from Play Console and keep the file at `store/data_safety.csv`, set `google_play.data_safety` in `store/listing.yaml` or `store.data_safety` in `nsgo.yaml`, or pass `-data-safety FILE`. `nsgo publish -target android`, `nsgo publish -store play` and `nsgo publish -data-safety FILE` validate the CSV before any request, post `safetyLabels` to Google Play's `applications.dataSafety` endpoint, and skip re-uploading an unchanged file. Once the current file has been uploaded, store builds stop emitting the `compliance.google_play.data_safety` reminder.

### Game Center and Play Games

Declare achievements, leaderboards and optional Game Center leaderboard sets once in `store/games.yaml` (`version: 1`):

```yaml
version: 1
default_locale: en-US
google_play:
  game_id: "123456789012"
achievements:
  - id: first_win
    points: 10
    image: icons/first-win.png
    locales:
      en-US: { name: First Victory, before_earned: Win your first match., after_earned: You won your first match! }
      zh-Hans: { name: 首次胜利, before_earned: 赢得你的第一场比赛。, after_earned: 你赢得了第一场比赛！ }
leaderboards:
  - id: high_scores
    sort_order: desc
    score_format: integer
    locales:
      en-US: { name: High Scores, suffix: points, suffix_singular: point }
      zh-Hans: { name: 最高分, suffix: 分, suffix_singular: 分 }
```

```sh
nsgo publish games -dry-run                       # validate IDs, points, formats, locales and images
nsgo publish games -store appstore,play           # create or update achievements and leaderboards idempotently
nsgo publish games -store play -game-id 123456789012
```

- Uses the same App Store Connect key and Google Play credentials as store listings (`gamesConfiguration v1configuration` uses the `androidpublisher` scope already requested). `-game-id` or `NSGO_PLAY_GAME_ID` overrides `google_play.game_id`.
- On App Store Connect, `nsgo publish games` enables Game Center when missing, uploads localization images, and stages unreleased achievements, leaderboards and sets for review with the next App Store version (`app_store.stage_releases: false` turns staging off).
- Google removed image upload from the published Games Configuration API; Play Games icons are uploaded in Play Console. Set `google_play.id` on an item when pinning or renaming an existing Play Games ID.

### App Clip experiences

For an iOS app with [`app_clip`](integration.md#app-clips), add `app_store.app_clip` in `store/listing.yaml` and each locale's `listing.yaml`:

```yaml
# store/listing.yaml
version: 1
app_store:
  app_clip:
    # bundle_id: dev.example.hello.Clip  # defaults to nsgo.yaml's app_clip.id
    action: OPEN                         # OPEN, VIEW or PLAY
    # advanced_experiences: clip-advanced.yaml
```

```yaml
# store/en-US/listing.yaml
app_store:
  app_clip:
    subtitle: Order coffee in seconds    # up to 56 characters
    header_image: clip/header.png        # 1800x1200 PNG or JPEG, no transparency
```

`nsgo publish -store appstore` attaches the default experience to the App Store version and reconciles its action, localizations and header images idempotently; unchanged runs make no App Clip writes. `-dry-run` validates the action, subtitle length and header image dimensions and alpha channel before any request. `advanced_experiences` optionally points to a `version: 1` YAML file under `store/` listing `experiences` (`link`, `action`, `default_language`, `is_powered_by`, `business_category`, `header_image`, `place` and `localizations`).

### App Store declarations

Keep App Store age rating, content rights, non-exempt encryption and custom EULA answers under `store/app_store/declarations.yaml` (`version: 1`, unknown keys refused). `nsgo publish -store appstore` validates the file before any request and patches only what differs from App Store Connect (and works with `declarations.yaml` alone when `store/listing.yaml` is absent):

```yaml
version: 1
age_rating:
  advertising: false
  age_assurance: false
  dating_and_relationships: false
  gambling: false
  health_or_wellness_topics: false
  loot_box: false
  messaging_and_chat: false
  parental_controls: false
  shared_location: false
  social_media: false
  unrestricted_web_access: false
  user_generated_content: false
  alcohol_tobacco_or_drug_use_or_references: NONE
  contests: NONE
  gambling_simulated: NONE
  guns_or_other_weapons: NONE
  horror_or_fear_themes: NONE
  mature_or_suggestive_themes: NONE
  medical_or_treatment_information: NONE
  profanity_or_crude_humor: NONE
  sexual_content_graphic_and_nudity: NONE
  sexual_content_or_nudity: NONE
  violence_cartoon_or_fantasy: NONE
  violence_realistic: NONE
  violence_realistic_prolonged_graphic_or_sadistic: NONE
content_rights: DOES_NOT_USE_THIRD_PARTY_CONTENT
# encryption:                              # only for apps using non-exempt encryption
#   app_description: Uses custom cryptography.
#   contains_proprietary_cryptography: true
#   contains_third_party_cryptography: false
#   available_on_french_store: false
#   document: export-compliance.pdf        # optional file relative to store/app_store/
#   builds: [BUILD_ID]                     # optional build IDs to assign the declaration to
# eula:                                    # optional custom EULA in place of Apple's standard EULA
#   file: eula.txt                         # or inline text: "..."
#   territories: [USA, CAN]                # 3-letter uppercase ISO 3166-1 alpha-3 codes
```

### App Store availability, pricing and pre-orders

Declare where an App Store app is sold, its price, scheduled price changes and pre-orders in `store/app_store/pricing.yaml`:

```yaml
version: 1
territories: all                 # "all" or a list of ISO 3166-1 alpha-3/alpha-2 codes, e.g. [USA, CAN, JPN]
available_in_new_territories: true
base_territory: USA
price: "4.99"                    # "free", a customer price in base_territory, or use price_point: <id>
schedule:
  - start_date: "2026-12-20"
    end_date: "2026-12-27"       # optional exclusive end date (US Pacific); returns to base price after
    price: "2.99"
pre_order:
  enabled: true
  release_date: "2026-06-01"
  territories:
    JPN:
      release_date: "2026-06-15"
```

- `nsgo publish -store appstore -dry-run` resolves each configured price to Apple's price point in `base_territory`, previews the equalized prices in other territories, and writes nothing; a price matching no price point fails before any write.
- Re-running `nsgo publish -store appstore` applies availability, pre-orders and price schedules idempotently, skipping writes when App Store Connect already matches. Apple's API cannot change `available_in_new_territories` after initial creation; a mismatch fails before writing.
- Google Play's API does not set a paid app's price or its distribution countries (only in-app products); configure them in Play Console. Validation rejects Play pricing fields (`google_play.price`, `google_play.countries`, or `store/google_play/pricing.yaml`) rather than ignoring them.

### Google Play products

Declare one-time products, purchase options, subscriptions, base plans and offers in `store/products.yaml` (`version: 1`) beside `store/listing.yaml`:

```yaml
version: 1
google_play:
  package_name: com.example.app   # optional when nsgo.yaml sets id
one_time_products:
  - id: pro_unlock
    localizations:
      en-US: { title: Pro Unlock, description: Unlock all offline features. }
      zh-Hans: { title: 专业版解锁, description: 永久解锁所有离线功能。 }
    price: { currency: USD, amount: "4.99" }
    regional_prices:
      JP: { currency: JPY, amount: "650" }
subscriptions:
  - id: pro_membership
    localizations:
      en-US: { title: Pro Membership, description: Sync across devices. }
      zh-Hans: { title: 专业会员, description: 跨设备同步与云端备份。 }
    base_plans:
      - id: monthly
        billing_period: P1M
        price: { currency: USD, amount: "9.99" }
        offers:
          - id: free-trial-7d
            eligibility: { acquisition: any_subscription }
            phases:
              - { duration: P7D, free: true }
```

```sh
nsgo publish -store play -products store/products.yaml -dry-run   # validate and print the remote diff
nsgo publish -store play -products store/products.yaml            # sync products idempotently
```

- When `store/products.yaml` sits beside `store/listing.yaml`, `nsgo publish -store play` syncs it too.
- Base prices derive regional prices across Google Play territories with `convertRegionPrices`, with per-region entries in `regional_prices` overriding the conversion.
- IDs, locales, character limits, base plan periods and offer phases are validated before any request; a second run with no changes sends no writes.
- Google Play has no API for license testers: to test purchases without being charged, add tester email addresses in **Play Console › Setup › License testing** and choose the test license response there.

## Customer reviews

List customer reviews across App Store Connect and Google Play with the same store credentials:

```sh
nsgo publish reviews -rating 1,2 -version current -json
nsgo publish reviews -store appstore -territory US,GB -since 2026-12-01 -unreplied
nsgo publish reviews -store play -language en -translate-to en -limit 20
nsgo publish reviews get -store appstore -id REVIEW_ID -json
```

Post or update a developer reply, or delete a reply on App Store Connect:

```sh
nsgo publish reviews reply -store appstore -id REVIEW_ID -text "Fixed in 1.4.1."
nsgo publish reviews reply -store play -id REVIEW_ID -text "Fixed in 1.4.1." -dry-run
nsgo publish reviews delete-reply -response RESPONSE_ID
nsgo publish reviews delete-reply -id REVIEW_ID
```

- `-version current` uses `nsgo.yaml`'s `version` (or `store/listing.yaml`'s `app_store.version`). On App Store Connect, `-platform` narrows the version lookup (`ios`, `macos`, `tvos`, `visionos`).
- `-rating` accepts comma-separated star values or ranges (`1,2`, `1-2`); `-since` and `-until` accept `YYYY-MM-DD` or RFC 3339 timestamps; `-sort` takes `newest` (default), `oldest`, `rating` or `-rating`.
- Replies are validated before reading credentials or sending a request: at most 5,970 characters on App Store Connect and 350 characters on Google Play. `-dry-run` validates without making network requests.
- Google Play's Android Publisher API returns only the last week of reviews with text and does not support deleting replies (send another `reply` to replace one).

### In-app purchases and subscriptions

Declare consumables, non-consumables, non-renewing subscriptions, and auto-renewable subscription groups in `store/products.yaml` (`version: 1`), with optional per-locale display names and descriptions in `store/<locale>/products.yaml` beside `listing.yaml`:

```yaml
version: 1
default_locale: en-US
base_territory: USA
products:
  - id: dev.example.app.coins100
    type: consumable
    reference_name: 100 Coins Pack
    review_note: Purchase coins from the shop tab.
    review_screenshot: review/coins.png
    price: { territory: USA, amount: "0.99", overrides: { JPN: "160" } }
    localizations:
      en-US: { name: 100 Coins, description: Spend coins on themes and hints. }
subscription_groups:
  - reference_name: Pro
    localizations:
      en-US: { name: Pro, custom_app_name: Example }
    subscriptions:
      - id: dev.example.app.pro_monthly
        reference_name: Pro Monthly
        period: 1m
        group_level: 1
        review_screenshot: review/pro.png
        price: { territory: USA, amount: "4.99" }
        localizations:
          en-US: { name: Pro Monthly, description: Unlimited cloud sync. }
        introductory_offers:
          - { mode: free_trial, duration: 1w, number_of_periods: 1 }
```

```sh
nsgo publish -store appstore -dry-run                         # validate products, screenshots and app IDs and print the diff
nsgo publish -store appstore                                  # sync listings (when present) and products idempotently
nsgo publish -products store/products.yaml -storekit App.storekit  # write a StoreKit configuration file for simulator testing
```

Validation runs before any HTTP request: it checks character limits, primary-locale localizations, review screenshot formats and dimensions, pricing and offer rules, and literal product IDs passed to `Products` or `Purchase` in the app's Go code. Base-territory prices resolve to App Store price points with other territories equalized unless overridden; new products are added to the version's App Store review submission and their review states are reported.

### App Store App Privacy

Keep the App Store's App Privacy declaration ("nutrition label") beside your listings as `store/app_privacy.yaml` (fastlane's `store/app_privacy_details.json` is also accepted):

```yaml
- category: OTHER_USER_CONTENT
  purposes: [APP_FUNCTIONALITY]
  data_protections: [DATA_NOT_LINKED_TO_YOU]
```

Apps that collect no data use:

```yaml
- data_protections: [DATA_NOT_COLLECTED]
```

Publishing App Privacy is opt-in (`-app-privacy`) because Apple's public App Store Connect API has no endpoint for it. It uses App Store Connect's private web endpoints, which can break when Apple changes them, and requires an Apple ID with access to the app rather than an API key. Sign in once to cache a reusable web session (never store your Apple ID password in the repository):

```sh
nsgo publish apple login -apple-id you@example.com
nsgo publish -app-privacy -dry-run                  # diff against the live declaration without changing anything
nsgo publish -store appstore -app-privacy           # upload listings with the API key, then apply and publish App Privacy
nsgo publish -app-privacy                           # apply and publish App Privacy alone
```

- Pass `-two-factor-code-command` (or `NSGO_APPLE_2FA_CODE_COMMAND`) and `NSGO_APPLE_PASSWORD` for non-interactive sign-in, `-two-factor-mode sms` when no trusted device is available, and `-provider` (or `-apple-provider`) to select a team on multi-team accounts.
- `nsgo publish apple status` checks the cached session; `nsgo publish apple logout` clears it.
- Set `NSGO_DISABLE_APPLE_WEB_SESSION=1` to disable all private Apple web-session endpoints (official App Store Connect API publish commands remain completely unaffected, and `nsgo publish apple logout` still clears local session caches).
- Without `-app-privacy`, API-key listing uploads never read the web session or `app_privacy.yaml` / `app_privacy_details.json`. If `-app-privacy` runs without a valid cached session, API-key uploads complete normally and the privacy step fails with sign-in instructions.

### Developer Portal App Groups, iCloud containers and Services IDs

Apple's public App Store Connect API cannot create App Groups, iCloud containers or Services IDs, nor assign App Groups or iCloud containers to Bundle IDs. With the same cached Apple web session from `nsgo publish apple login`, opt in to sync what `nsgo.yaml` declares (`apple.app_group` or `group.<id>` for widgets, Live Activities, share extensions, App Clips and asset packs; `cloud.containers` / `icloud.containers` / `apple.icloud.containers`; and `apple.services_id`):

```sh
nsgo publish apple ids -dry-run                   # preview creates and Bundle ID assignments without changing anything
nsgo publish apple ids                            # create missing identifiers and assign them to Bundle IDs idempotently
nsgo publish apple ids -developer-team ABCDE12345 # pick a Developer Portal team explicitly on multi-team accounts
```

- Uses Apple Developer Portal's private web endpoints and an Apple ID web session rather than an API key; without a cached session it fails with sign-in instructions, leaving API-key steps unaffected.
- iCloud containers are permanent in Apple Developer Portal and cannot be deleted; review `-dry-run` first.
- After assignments change, regenerate or re-download the provisioning profiles for the affected Bundle IDs so the next store build grants them. A repeat run changes nothing.

### Sandbox testers

Manage App Store Connect sandbox testers for in-app purchase testing from the command line. Listing, updating territory, interrupted purchases or subscription renewal rates, and clearing purchase history use Apple's public App Store Connect v2 API with the same API key as store listings:

```sh
nsgo publish sandbox list                                                        # list all sandbox testers
nsgo publish sandbox list -territory US -json                                    # filter by territory (alpha-2 or alpha-3)
nsgo publish sandbox update -email tester@example.com -territory JPN \
  -subscription-renewal-rate MONTHLY_RENEWAL_EVERY_FIVE_MINUTES \
  -interrupt-purchases=false
nsgo publish sandbox clear-history -email tester@example.com -confirm            # reset purchase history
```

Creating and deleting sandbox testers are opt-in (`-web`) because Apple's public App Store Connect API does not expose them. They use App Store Connect's private web session endpoints, which can break when Apple changes them, and require a cached Apple web session from `nsgo publish apple login`:

```sh
nsgo publish sandbox create -web -first-name Jane -last-name Tester \
  -email jane+sandbox@example.com -territory USA                                 # prompts for password or reads NSGO_SANDBOX_PASSWORD
nsgo publish sandbox delete -web -id SANDBOX_ACCOUNT_ID -confirm
```

- `-web` commands never read the API key; pass `-apple-id` or `-provider` when selecting a specific cached session or team.
- `delete` preflights every requested ID against Apple's private account list, refuses family members, missing or duplicated IDs, or incomplete snapshots, and verifies removal with a follow-up list.
- Google Play license testers have no API and are managed in Play Console only (Setup → License testing).

### App Store Connect API keys

With a cached Account Holder or Admin web session (`nsgo publish apple login`), manage App Store Connect API keys and check a configured key's role before uploading:

```sh
nsgo publish apple api-keys create -name "CI Release" -role APP_MANAGER -output ~/keys/AuthKey.p8
nsgo publish apple api-keys list
nsgo publish apple api-keys revoke -key-id KEY_ID -confirm
nsgo publish apple api-keys check -steps uploads,metadata
```

- `create` writes the one-time `.p8` file with mode `0600` to `-output` (refusing paths inside an NSGo project or Git repository, or existing files) and prints `NSGO_APP_STORE_KEY`, `NSGO_APP_STORE_KEY_ID` and `NSGO_APP_STORE_ISSUER` for CI.
- `check` reads `-key-id` (defaulting to `NSGO_APP_STORE_KEY_ID` or `NSGO_NOTARY_KEY_ID`) and verifies it is active and holds a role allowed for `-steps` (`uploads`, `metadata`, `signing`, `sales`, `finance`, `reviews`, `marketing`).
- Pass `-check-role` to `nsgo publish ios`, `nsgo publish macos`, `nsgo publish -store appstore` or `nsgo publish games -store appstore` to run that role check before any upload.

### Store compliance

Track each store's questionnaires; a store build reminds you of those still `false`:

```yaml
compliance:
  app_store: { age_rating: false }
  google_play: { data_safety: false }
  steam: { content_survey: false }
```

When `store/app_store/declarations.yaml` declares `age_rating`, the `compliance.app_store.age_rating` reminder no longer fires. Complete Apple's [age rating](https://developer.apple.com/help/app-store-connect/manage-app-information/set-an-app-age-rating), [privacy](https://developer.apple.com/help/app-store-connect/manage-app-information/manage-app-privacy) and [encryption](https://developer.apple.com/help/app-store-connect/manage-app-information/determine-and-upload-app-encryption-documentation) answers, Google's [Data safety](https://support.google.com/googleplay/android-developer/answer/10787469) and Steam's [Content Survey](https://partner.steamgames.com/doc/gettingstarted/contentsurvey). `apple.info.ITSAppUsesNonExemptEncryption` answers the encryption question in the build.

## App Store Connect

### Create the app record

Before uploading builds or listings for a new app, register its bundle ID in Apple Developer and create the App Store Connect app record. Apple's public App Store Connect API cannot create apps; `nsgo publish apple create` opts into App Store Connect's private web endpoints using the cached web session from `nsgo publish apple login` (never store your Apple ID password in the repository):

```sh
nsgo publish apple login -apple-id you@example.com
nsgo publish apple create -dry-run                  # check whether the record exists and preview the payload
nsgo publish apple create                           # create the app record, or no-op if the bundle ID already exists
```

- Reads defaults from `nsgo.yaml` (`name`, `id`, `version`, `build.targets` and `i18n.source`) and `store/listing.yaml` (`default_locale`, primary locale `title`, `app_store.bundle_id`, `app_store.sku`, `app_store.platform` / `platforms`, `app_store.version`, `app_store.company_name`, `app_store.user_access` and `app_store.users`). Flags override any field (`-name`, `-bundle-id`, `-sku`, `-primary-locale`, `-platform`, `-version`, `-company-name`, `-access full|limited`, repeatable `-user ID`, `-auto-rename=false`).
- Re-running when the bundle ID already has an App Store Connect record reports it and changes nothing.
- `-access full` or `-access limited` applies team access through the web session; adding `-user ID` with `-access limited` grants specific limited-visibility users through the public App Store Connect API key.
- API-key commands (`nsgo publish -store appstore`, `nsgo publish ios`, `nsgo publish macos` and `nsgo publish games`) never read the web session.

### Upload builds

Register missing bundle IDs and capabilities and fetch App Store provisioning profiles into the tool's cache with `nsgo sign` (see [App Store Connect signing](signing.md#app-store-connect-signing)), or name profiles in `nsgo.yaml`'s `sign` section, then build, upload and distribute to TestFlight:

```sh
nsgo sign -target ios
nsgo build -target ios -channel store
nsgo publish ios path/to/Hello.ipa
nsgo publish macos path/to/Hello.pkg
nsgo publish ios -group "Internal QA" -uses-non-exempt-encryption=false path/to/Hello.ipa
nsgo publish ios -testflight testflight.yaml -dry-run path/to/Hello.ipa
```

The tool checks the build number, validates TestFlight groups and testers before uploading, reports processing, and then applies TestFlight distribution settings. Raise `build_number` for each upload.

Configure TestFlight distribution in `nsgo.yaml` under `apple.testflight` (flags override these values):

```yaml
apple:
  testflight:
    groups: [Internal QA, External Beta]    # beta group names or IDs
    testers: [alice@example.com]            # optional individual testers
    file: store/testflight.yaml             # declarative groups and testers synced idempotently
    uses_non_exempt_encryption: false       # answers export compliance when Info.plist omits ITSAppUsesNonExemptEncryption
    submit_for_review: true                 # submits external builds for Beta App Review (default true)
    notify: true                            # automatic tester notifications (default true)
    feedback_email: beta@example.com
    review:
      contact_first_name: Jane
      contact_last_name: Doe
      contact_email: jane@example.com
      contact_phone: "+1-555-0100"
      notes: Sign in with the demo account.
      demo_account_required: true
      demo_account_name: reviewer@example.com  # password comes from NSGO_BETA_DEMO_PASSWORD
```

- Put per-locale TestFlight notes in `store/<locale>/what_to_test.md` (or `what_to_test` in `<locale>/listing.yaml`) and beta app descriptions in `store/<locale>/beta_description.md`. `app_store.feedback_email` and `app_store.beta_review` can also live in `store/listing.yaml`.
- Keep groups and testers in a versioned YAML file (`apple.testflight.file` or `-testflight FILE`): missing groups and testers are created idempotently and existing memberships are left untouched. Any requested group or tester missing from both App Store Connect and the file fails before upload.
- Distributing to an external group submits the build for Beta App Review unless `-submit=false` (or `submit_for_review: false`) is set. Never store the demo account password in YAML; pass it in `NSGO_BETA_DEMO_PASSWORD`.
- `-uploaded` applies these settings to the package's build that App Store Connect already has, without uploading it again: `nsgo publish ios -group "Internal QA" Hello.ipa` first, then `nsgo publish ios -uploaded -group "External Beta" Hello.ipa` once it was tried, so Apple reviews the build you tested.
- `-dry-run` validates the package, listings, TestFlight file and App Store Connect preflight state without uploading or modifying App Store Connect.

Once App Store Connect finishes processing the build and `nsgo publish -store appstore` has updated the version's metadata, submit the version for App Review:

```sh
nsgo publish review -dry-run          # check readiness and show what would be attached, set and submitted
nsgo publish review                   # attach the processed build, write review details and release type, and submit
nsgo publish review -build 42         # pick a specific build number
nsgo publish release -store appstore -apple-file app.ipa -prepare-review -plan # preview the version and build attachment without syncing a listing
nsgo publish review -whats-new en-US=notes.txt -dry-run # preview only the update notes and submission, preserving other listing fields
nsgo publish review -cancel           # withdraw a submission that is still waiting for review
```

Use `nsgo publish review -build 42 -resubmit` only after addressing the review feedback on the existing submission. It requires an explicit `-build`, refuses multiple items or a different attached binary and preserves existing attachments. Once the item is ready, a retry submits it without rewriting the review details. Use `-dry-run` to check the correction first. This does not send a message to App Review.

Keep App Review details in `store/review.yaml` and set `app_store.release_type` (`manual`, `after_approval`, or `scheduled` with an RFC 3339 `earliest_release_date`) in `store/listing.yaml`:

```yaml
version: 1
contact:
  first_name: Jane
  last_name: Doe
  email: review@example.com
  phone: "+1 555 010 1234"
demo_account_required: false
notes: "Sign in to test cloud sync."
# attachments:
#   - attachments/walkthrough.mp4
```

- When `demo_account_required: true`, set `NSGO_APP_STORE_DEMO_USER` and `NSGO_APP_STORE_DEMO_PASSWORD` in the environment; `review.yaml` refuses credential fields and the password is never printed.
- Readiness checks run before any write and name every missing item (build, export compliance, review contact, localizations, screenshots or age rating). Re-running against a version already waiting for or in review reports its state and changes nothing.

Once App Review approves a version, release a manually held version or control its 7-day phased release (1%, 2%, 5%, 10%, 20%, 50%, 100%) from any OS:

```sh
nsgo publish -store appstore -phased-release              # or set app_store.phased_release: true in store/listing.yaml
nsgo publish appstore release                             # release a version in PENDING_DEVELOPER_RELEASE
nsgo publish appstore phased-release status               # report version state, rollout day and percentage
nsgo publish appstore phased-release enable               # turn phased release on before release
nsgo publish appstore phased-release pause                # pause an active phased rollout
nsgo publish appstore phased-release resume               # resume a paused phased rollout
nsgo publish appstore phased-release complete             # release immediately to 100% of users
nsgo publish appstore phased-release disable              # remove an unstarted phased release before release
```

Each command resolves the bundle ID, platform and version from `nsgo.yaml` and optional `store/listing.yaml` (override with `-platform`, `-version`, `-bundle-id`, `-app-id` or `-listings`), and refuses actions in states App Store Connect would reject before writing.

### Apple agreements

App Store Connect blocks uploads and API writes when the Apple Developer Program License Agreement is pending or expired, and paid apps or in-app purchases cannot be sold without an active Paid Applications Agreement (including tax and banking forms).

- `nsgo publish ios`, `nsgo publish macos` and `nsgo publish -store appstore` detect App Store Connect's missing or expired agreement API errors before uploading and tell you which agreement the Account Holder must accept.
- When a cached Apple web session exists (`NSGO_APPLE_WEB_SESSION`, `-session FILE`, or `apple-web-session.json` in the user's cache directory under `nsgo/`), publishing runs a read-only check against App Store Connect's agreement alert banner and Developer Portal agreement history before uploading, and warns when `apple.purchases: true` or `-paid` is set without an active Paid Applications Agreement. It never accepts agreements automatically.
- Inspect, download, or explicitly accept pending Developer Portal agreements as the Account Holder:

```sh
nsgo publish agreements status [-team ID] [-paid] [dir]
nsgo publish agreements download -id AGREEMENT_ID -out agreement.pdf
nsgo publish agreements accept -id AGREEMENT_ID -confirm
```

These commands use App Store Connect and Developer Portal web-session endpoints (separate from API keys), which are private to Apple and require a cached Apple Account web session.
Good to know:

- Every Apple bundle carries a privacy manifest; `apple.privacy` adds your app's declarations.
- Scroll edge effects and some backdrop blurs use private Core Animation APIs, as Apple's own controls do; App Review could object.
- `apple.multiple_scenes: true` lets iPad users open several windows of the app.

## CI JSON output and exit codes

Store publishing commands (`nsgo publish -target android`, `nsgo publish ios|macos`, and `nsgo publish -store`) accept `-json` and share documented exit codes:

```sh
nsgo publish -target android -track internal -json
nsgo publish ios -json path/to/Hello.ipa
nsgo publish -store all -dry-run -json
```

- With `-json`, standard output receives one versioned JSON object (`schema_version: 1`) containing `ok`, `command`, `action`, `warnings`, the store identifiers returned (`google_play.package`, `version_code`, `track`, `edit_id`, `committed`; `app_store.app_id`, `build_id`, `processing_state`; `listings.app_store.version_id`, `listings.google_play.edit_id`, or `planned` entries under `-dry-run`), and `error` on failure. Progress and diagnostics stay on standard error.
- Without `-json`, standard output stays empty and human output on standard error is unchanged.

| Exit code | Error code | Meaning |
| --- | --- | --- |
| `0` | — | Command succeeded |
| `1` | `GENERAL_ERROR` | Other or unexpected error |
| `2` | `USAGE_ERROR` | Invalid flags, missing required option, or extra arguments |
| `3` | `AUTH_ERROR` | Missing or invalid credentials, or store refused authentication (`401`/`403`) |
| `4` | `API_ERROR` | Store API returned an error (`error.http_status` and `error.reason` in JSON) |
| `5` | `NETWORK_ERROR` | Transport, DNS, connection, or timeout failure |
| `6` | `VALIDATION_ERROR` | Local or preflight validation failed before upload (for example an over-long listing field or duplicate build) |
| `7` | `THRESHOLD_BREACHED` | Release gate or metric threshold breached |

## Release status

Inspect App Store Connect and Google Play release state in one read-only run:

```sh
nsgo publish status                                              # both stores
nsgo publish status -store appstore -watch -until approved -timeout 2h
nsgo publish status -store appstore -watch -until processed -json
nsgo publish status -store play -track production -json
```

- App Store Connect reports the latest builds and their processing state, TestFlight distribution and beta review state, the latest App Store version, its review submission state, and phased release progress. `-platform` filters by `ios`, `macos`, `tvos` or `visionos`.
- Google Play lists every track's releases with version codes, status, staged rollout fraction and release notes locales, discarding its read-only edit without committing. `-track` limits the query to one track.
- `-watch` polls on `-interval` (default `30s`) with an optional `-timeout`. `-until` implies `-watch` and waits for `processed`, `testflight-ready`, `approved`, `ready-for-sale`, `completed` (Play), or `change`, exiting 0 when reached and non-zero on timeout or a terminal failure (`REJECTED`, `METADATA_REJECTED`, `INVALID_BINARY`, `DEVELOPER_REJECTED`, `UNRESOLVED_ISSUES`, `FAILED`, `INVALID`, `halted`).
- `-json` writes a versioned (`version: 1`) JSON object to standard output while keeping watch progress on standard error. Each entry of `appStore.builds` has its own `internalBuildState` and `externalBuildState`, so a script can wait for one build while a newer one is processed.
## Store reports

Download sales, financial, statistics and analytics reports from either store as decompressed TSV or CSV files:

```sh
# App Store Connect (requires NSGO_APP_STORE_KEY/KEY_ID/ISSUER and vendor number)
nsgo publish reports -store appstore -report sales -vendor 12345678 -date 2026-03-01
nsgo publish reports -store appstore -report finance -vendor 12345678 -date 2026-02 -region ZZ
nsgo publish reports -store appstore -report analytics -app dev.example.app -output reports/

# Google Play (reads the developer Cloud Storage bucket with the Play service account)
nsgo publish reports -store play -report earnings -bucket pubsite_prod_rev_1234567890 -date 2026-02
nsgo publish reports -store play -report installs -bucket pubsite_prod_rev_1234567890 -date 2026-02 -dimension country
nsgo publish reports -store play -report earnings -bucket pubsite_prod_rev_1234567890 -list -json
```

- `-output` accepts a file path, a directory, or `-` for standard output (saving a Play financial archive to a `.zip` path keeps the raw archive). `-json` writes a JSON summary of written or listed reports.
- App Store Connect uses `NSGO_APP_STORE_VENDOR_NUMBER` (or `-vendor`) for `sales` and `finance`, and creates an `ONGOING` analytics report request once when missing before downloading its instances on subsequent runs (`-list` stays read-only and never creates a request).
- Google Play uses `NSGO_PLAY_REPORTS_BUCKET` (or `-bucket`, accepting `gs://...` URIs from Play Console -> Download reports) or `NSGO_PLAY_DEVELOPER_ID` (`pubsite_prod_rev_<id>`). Grant the service account **View app information and download bulk reports (read-only)** under Play Console -> Users and permissions -> Account permissions.

## Store asset packs

Large assets can download separately from the base app, on Android and iOS:

```yaml
mobile:
  asset_packs:
    - {name: levels, dir: resources/levels, delivery: install-time}
    - {name: voices, dir: large-assets/voices, delivery: fast-follow}
```

- `install-time` arrives with the app; `fast-follow` right after.
- Read them from a goroutine with `mobile.AssetPackReady` and `mobile.OpenAssetPackFile`.
- On Android, Play stores `fast-follow` packs where only its Asset Delivery SDK finds them, so only an app in a Gradle host reads them ([embedding](../embedding.md#android)); `install-time` packs read everywhere.
- iOS needs Xcode 26, an App Group and `sign.asset_packs_profile`; upload the `.aar` files with the IPA ([Apple's guide](https://developer.apple.com/documentation/backgroundassets/creating-managed-asset-packs)).

## Steam depots

Configure your Steamworks App ID and target-to-depot map in `nsgo.yaml`:

```yaml
steam:
  app_id: 480
  depots:
    macos_universal: 481
    windows_x64: 482
    linux_x64: 483
```

Build the depots, then upload them through SteamPipe:

```sh
nsgo build -channel steam -target macos_universal,windows_x64,linux_x64
nsgo publish -store steam -branch beta -live
```

- Set `STEAM_USERNAME` to your Steam build account. Authenticate with a cached Steam Guard session (`steamcmd +login <user> +quit`), or pass `STEAM_CONFIG_VDF` (base64-encoded `config.vdf`, raw VDF text, or a path to `config.vdf`) in CI. If `steamcmd` is not on `PATH`, `nsgo` downloads and caches it for the host.
- `-live` sets `SetLive` on a non-default `-branch` (Steam does not allow setting the `default` branch live from `steamcmd`; omit `-live` and promote it in Steamworks).
- `-dry-run` writes `app_build_<appid>.vdf` and `depot_build_<depotid>.vdf` under `dist/steam/` and prints the `steamcmd` command without credentials. `-preview` sets `Preview 1` to validate with `steamcmd` without uploading.
- `-target`, `-version`, `-output`, and `-desc` override the selected depots, version, build output directory, and SteamPipe build description.
- Linux x64 depots bring GTK 4 for the Steam Linux Runtime; keep `nsgo-gtk/` beside `steam-launch.sh`. Steam handles updates. For local testing, `steam.app_id` alone writes `steam_appid.txt` during `nsgo dev`.
