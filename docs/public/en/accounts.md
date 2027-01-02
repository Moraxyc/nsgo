---
title: Sign-in and purchases
description: Biometrics, OAuth, Sign in with Apple, in-app purchases and store reviews.
group: Platform features
order: 69
---

## Biometrics

`cx.BiometricAvailability` says whether Face ID, Touch ID, a fingerprint or Windows Hello is set up; `cx.DeviceCredentialAvailable` says whether a device passcode, PIN, pattern, Mac or Linux login password or Windows Hello credential is configured. `cx.AuthenticateBiometric` asks for biometrics alone on Apple, Android and HarmonyOS (and Windows Hello on Windows), and is unavailable on Linux; `cx.AuthenticateUser` with `AllowDeviceCredential: true` falls back to the device credential when biometrics are unavailable, not enrolled or locked out:

```go
cx.DeviceCredentialAvailable(func(ok bool) {
	if !ok {
		return
	}
	cx.AuthenticateUser("Confirm deleting this account", core.UserAuthOptions{AllowDeviceCredential: true}, func(result core.BiometricResult) {
		switch result {
		case core.BiometricSuccess:
			deleteAccount()
		case core.BiometricLockedOut:
			showLockedOut()
		}
	})
})
```

A biometric-only request after too many failed attempts answers `core.BiometricLockedOut`; retrying with `AllowDeviceCredential: true` lets the OS unlock biometry with the device credential. Face ID needs `NSFaceIDUsageDescription` in `apple.info`; Android needs `USE_BIOMETRIC`. In headless tests, configure `nsgotest.App.BiometricAvailability`, `DeviceCredentialAvailable`, `BiometricAnswer` or `AuthenticationAnswer`, and inspect `AuthenticationRequests`.

On Linux, `cx.AuthenticateUser` with `AllowDeviceCredential: true` shows the desktop's own polkit dialog, which takes the login password, or a fingerprint where the system is set up for it. It works in the `.deb` and Arch package, which install the polkit action it needs; in an AppImage, a Flatpak or `nsgo dev`, or in a session without a polkit agent, `cx.DeviceCredentialAvailable` answers false. The dialog names the app but cannot show your reason, so say why in the app before asking. KDE Plasma does not tell a cancelled dialog from a failed one, so cancelling there answers `core.BiometricFailure`. To write the dialog's message yourself, put a policy with the action `<app id>.authenticate` at `polkit-1/actions/<app id>.policy` in `linux.share`; in both, a hyphen replaces any character of the ID but letters, digits, periods and hyphens.

## Signing in

`cx.AuthSession` signs in with an OAuth provider through the system's sign-in session or the browser, not a web view. The app keeps the protocol: it makes the PKCE verifier and state, and checks the callback.

```go
verifier, challenge, state := newPKCE() // the app's own
cx.AuthSession(func(redirect string) string {
	q := url.Values{"client_id": {clientID(redirect)}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {"openid email"},
		"state": {state}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	return "https://accounts.example.com/authorize?" + q.Encode()
}, core.AuthSessionOptions{Scheme: "com.example.app", Path: "/oauth2redirect", Timeout: 5 * time.Minute}, func(callback string, err error) {
	if errors.Is(err, core.AuthCancelled) {
		return
	}
	if err != nil {
		showError(err)
		return
	}
	u, _ := url.Parse(callback)
	if u.Query().Get("state") == state {
		exchangeCode(u.Query().Get("code"), verifier)
	}
})
```

- Register both redirects with the provider: `com.example.app:/oauth2redirect` with a scheme, and `http://127.0.0.1:<port>/oauth2redirect` on desktops. Android, Windows and Linux need the scheme in `url_schemes`.
- `errors.Is(err, core.AuthCancelled)` means the user closed it, not a failure.
- Give the session a `Timeout` or a cancel button: a closed browser tab says nothing.
- Mini programs use `cx.SignInMiniProgram` instead, which gives a code for your server to exchange.

### Web view cookies

`cx.SetWebCookies` signs web views in with cookies you already have, HttpOnly ones included:

```go
cx.SetWebCookies([]core.WebCookie{
	{Name: "SID", Value: sid, Domain: ".example.com", Expires: expires, Secure: true, HTTPOnly: true},
}, func(err error) {
	if err == nil {
		page.Set(core.WebSrc("https://www.example.com/"))
	}
})
```

`cx.WebCookies` reads them back, and `cx.ClearWebsiteData` signs out of every site:

```go
cx.WebCookies(core.WebCookieFilter{Domain: "example.com"}, func(cookies []core.WebCookie, err error) {
	signedIn.Set(err == nil && slices.ContainsFunc(cookies, func(c core.WebCookie) bool { return c.Name == "SID" }))
})
```

For a web view with a named `DataStore` (macOS 14+, iOS 17+, Windows and Linux), pass `DataStore` on `core.WebCookieFilter` and use `cx.SetWebCookiesIn`, `cx.ClearWebsiteDataIn` and `cx.DeleteWebsiteDataStore`.

## Sign in with Apple

`cx.SignInWithApple` shows Apple's sign-in sheet on macOS, iOS and tvOS. Apple gives the email and name only the first time, so keep them. The server checks the token's nonce.

```go
nonce := rand.Text() // also sent to the server, which checks the token's claim against its SHA-256
cx.SignInWithApple(core.AppleSignInOptions{FullName: true, Email: true, Nonce: nonce}, func(c core.AppleCredential, err error) {
	switch {
	case errors.Is(err, core.AppleSignInCancelled):
	case err != nil:
		showError(err)
	default:
		signInOnServer(c.IdentityToken, c.AuthorizationCode, nonce, c.GivenName, c.FamilyName, c.Email)
	}
})
cx.AppleCredentialState(savedUser, func(s core.AppleCredentialState, err error) {
	if err == nil && s == core.AppleCredentialRevoked {
		signOut()
	}
})
```

Turn on the entitlement in `nsgo.yaml`; the provisioning profile must allow it:

```yaml
apple:
  sign_in_with_apple: true  # com.apple.developer.applesignin, in iOS and tvOS packages and Mac App Store builds
```

## Sign in with Google

`cx.SignInWithGoogle` requests a Google ID token through Android's Credential Manager (`GetGoogleIdOption`) in an embedded Gradle host (`nsgo build -embed`). Standalone Android APKs and other targets keep zero Google Identity / Credential Manager bytecode, report `cx.Env().CanSignInWithGoogle()` false, and answer `core.GoogleSignInUnavailable` (use `cx.AuthSession` for cross-platform OAuth 2.0 + PKCE).

```go
nonce := rand.Text() // sent to your server, which checks the token's nonce claim against its SHA-256
cx.SignInWithGoogle(core.GoogleSignInOptions{
	ServerClientID:             serverClientID, // your OAuth 2.0 Web client ID
	Nonce:                      nonce,
	FilterByAuthorizedAccounts: true,
}, func(c core.GoogleCredential, err error) {
	switch {
	case errors.Is(err, core.GoogleSignInCancelled):
	case errors.Is(err, core.GoogleSignInNoCredentials):
		// Retry with FilterByAuthorizedAccounts: false to show all Google accounts on the device.
	case err != nil:
		showError(err)
	default:
		verifyGoogleIDTokenOnServer(c.IDToken, nonce)
	}
})
```

### Android (embedded host)

Build the Android library with `nsgo build -embed -target android_arm64` and add Credential Manager and Google ID in your Gradle host:

```kotlin
// app/build.gradle.kts
dependencies {
	implementation(files("libs/MyApp.aar"))
	implementation("androidx.credentials:credentials:1.5.0")
	implementation("androidx.credentials:credentials-play-services-auth:1.5.0")
	implementation("com.google.android.libraries.identity.googleid:googleid:1.1.1")
}
```

When those dependencies are on the host's classpath, NSGo reflects onto `CredentialManager` and `GetGoogleIdOption` automatically and `cx.Env().CanSignInWithGoogle()` becomes `true`. Keep the reflected classes when shrinking (`R8` / ProGuard, also listed in `internal/platform/android/runtime/play-review.pro`):

```proguard
-keep interface androidx.credentials.CredentialManager { *; }
-keep class androidx.credentials.CredentialManager$Companion { *; }
-keep class androidx.credentials.CredentialOption { *; }
-keep class androidx.credentials.GetCredentialRequest { *; }
-keep class androidx.credentials.GetCredentialRequest$Builder { *; }
-keep class androidx.credentials.GetCredentialResponse { *; }
-keep class androidx.credentials.Credential { *; }
-keep class androidx.credentials.CustomCredential { *; }
-keep interface androidx.credentials.CredentialManagerCallback { *; }
-keep class androidx.credentials.exceptions.GetCredentialException { *; }
-keep class androidx.credentials.exceptions.GetCredentialCancellationException { *; }
-keep class androidx.credentials.exceptions.NoCredentialException { *; }
-keep class androidx.credentials.exceptions.GetCredentialUnsupportedException { *; }
-keep class androidx.credentials.exceptions.GetCredentialProviderConfigurationException { *; }
-keep class com.google.android.libraries.identity.googleid.GetGoogleIdOption { *; }
-keep class com.google.android.libraries.identity.googleid.GetGoogleIdOption$Builder { *; }
-keep class com.google.android.libraries.identity.googleid.GoogleIdTokenCredential { *; }
-keep class com.google.android.libraries.identity.googleid.GoogleIdTokenCredential$Companion { *; }
-keep class com.google.android.libraries.identity.googleid.GoogleIdTokenParsingException { *; }
```

Hosts that want custom Credential Manager handling or test injection can also implement `dev.oneo.nsgo.NsgoGoogleSignInBridge` and register it with `engine.setGoogleSignInBridge(bridge)` (or `nsgoView.setGoogleSignInBridge(bridge)`). In headless tests, enable `core.Environment{SignInWithGoogle: true}`, configure `nsgotest.App.GoogleSignIn`, and inspect `nsgotest.App.GoogleSignIns`.

## In-app purchases

Sell through the App Store on macOS, iOS and tvOS, or through Google Play Billing from an embedded Android host. On Apple targets, enable StoreKit in `nsgo.yaml`:

```yaml
apple:
  purchases: true  # StoreKit's library, in macOS, iOS and tvOS packages; no entitlement is needed
```

```go
cx.OnPurchaseUpdate(func(t core.Transaction) { // renewals, approved purchases, other devices', refunds, and unfinished ones at launch
	verifyAndDeliver(t.Signed, func() { cx.FinishTransaction(t.ID, nil) })
})
cx.Products([]string{"com.example.pro.monthly"}, func(products []core.Product, err error) {
	if err == nil && len(products) > 0 {
		price.Set(products[0].DisplayPrice)
	}
})
cx.Purchase("com.example.pro.monthly", core.PurchaseOptions{AccountToken: userUUID}, func(t core.Transaction, err error) {
	switch {
	case errors.Is(err, core.PurchaseCancelled):
	case errors.Is(err, core.PurchasePending):
		showWaiting() // its transaction comes through OnPurchaseUpdate
	case err != nil:
		showError(err)
	default:
		verifyAndDeliver(t.Signed, func() { cx.FinishTransaction(t.ID, nil) })
	}
})
```

Apps without a server that unlock directly on the device must check `t.Verified`, and can call `cx.SubscriptionStatus` to tell whether a subscription will renew, expire, or needs a payment update:

```go
cx.CurrentEntitlements(func(txs []core.Transaction, err error) {
	if err != nil {
		return
	}
	for _, t := range txs {
		if !t.Verified {
			continue // StoreKit answered .unverified; do not unlock on-device
		}
		if t.ProductID == "com.example.pro.monthly" {
			pro.Set(true)
		}
	}
})
cx.SubscriptionStatus(groupID, func(statuses []core.SubscriptionStatus, err error) {
	if err != nil {
		return
	}
	for _, s := range statuses {
		if !s.Verified || !s.Transaction.Verified {
			continue
		}
		date := s.Transaction.ExpirationDate.Format("Jan 2")
		switch {
		case s.State == core.RenewalInBillingRetry || s.State == core.RenewalInGracePeriod:
			statusLabel.Set("Payment issue — update your billing method")
		case s.State == core.RenewalSubscribed && s.Transaction.Offer != nil && s.Transaction.Offer.PaymentMode == core.OfferFreeTrial:
			statusLabel.Set("Free trial ends on " + date)
		case s.State == core.RenewalSubscribed && s.WillAutoRenew:
			statusLabel.Set("Renews on " + date)
		case s.State == core.RenewalSubscribed:
			statusLabel.Set("Expires on " + date)
		}
	}
})
```

- Show the store's `DisplayPrice`, never your own.
- Unverified transactions are passed through with `t.Verified == false` so servers still receive `t.Signed`: apps that unlock on the device without a server must check `t.Verified` (and `s.Verified && s.Transaction.Verified` for `SubscriptionStatus`), while server-backed apps verify `t.Signed` (StoreKit's JWS on Apple, the Play purchase token on Android) and `s.SignedRenewalInfo` on their server, deliver, then call `cx.FinishTransaction`.
- Register `OnPurchaseUpdate` at launch: it gets renewals, approvals, refunds and unfinished transactions.
- `cx.CurrentEntitlements` says what the user owns; `cx.SubscriptionStatus` reports auto-renewal, billing-retry, grace-period, expired and revoked state for a subscription group; a Restore button calls `cx.SyncPurchases`. On Google Play, `WillAutoRenew` maps to `Purchase.isAutoRenewing()` while `Transaction.Offer`, `RenewsToProductID`, `ExpirationReason`, `GracePeriodEnd` and `SignedRenewalInfo` stay at their zero values because Play's client `Purchase` does not expose them.
- `cx.ManageSubscriptions` opens Apple's subscription screen or your Android bridge's handler; `cx.RequestRefund` opens Apple's refund sheet (Google Play has no in-app refund sheet and answers `core.PurchasesUnavailable`).

### Android (embedded host)

Standalone `nsgo build` APKs remain zero-toolchain and do not bundle Google Play Billing bytecode ([#3111](https://github.com/nsgo-dev/nsgo/issues/3111)), so they report `cx.Env().CanPurchase()` false and answer `core.PurchasesUnavailable`. To sell on Android through the same `core` purchase API, embed the app in a Gradle host (`nsgo build -embed -target android_arm64`), add Google Play Billing in Gradle, implement `dev.oneo.nsgo.NsgoBillingBridge`, and register it on `NsgoEngine` (or `NsgoView`):

```kotlin
// app/build.gradle.kts
dependencies {
	implementation(files("libs/MyApp.aar"))
	implementation("com.android.billingclient:billing:7.1.1")
}
```

```java
import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import com.android.billingclient.api.*;
import dev.oneo.nsgo.NsgoBillingBridge;
import java.util.*;
import java.util.concurrent.ConcurrentHashMap;

public final class PlayBillingBridge implements NsgoBillingBridge {
	private final BillingClient client;
	private final Map<String, ProductDetails> detailsById = new ConcurrentHashMap<>();
	private final Map<String, Purchase> purchasesById = new ConcurrentHashMap<>();
	private volatile TransactionUpdateListener updateListener;
	private volatile TransactionCallback pendingPurchase;

	public PlayBillingBridge(Context appContext) {
		this.client = BillingClient.newBuilder(appContext)
				.enablePendingPurchases(PendingPurchasesParams.newBuilder().enableOneTimeProducts().build())
				.setListener(this::onPurchasesUpdated)
				.build();
	}

	@Override
	public void setTransactionUpdateListener(TransactionUpdateListener listener) {
		this.updateListener = listener;
	}

	private void withConnection(Runnable ready, java.util.function.BiConsumer<String, String> fail) {
		if (client.isReady()) {
			ready.run();
			return;
		}
		client.startConnection(new BillingClientStateListener() {
			@Override public void onBillingSetupFinished(BillingResult res) {
				if (res.getResponseCode() == BillingClient.BillingResponseCode.OK) ready.run();
				else fail.accept(ERROR_FAILED, res.getDebugMessage());
			}
			@Override public void onBillingServiceDisconnected() {}
		});
	}

	@Override
	public void queryProducts(List<String> ids, ProductsCallback cb) {
		withConnection(() -> {
			List<QueryProductDetailsParams.Product> subs = new ArrayList<>();
			for (String id : ids) {
				subs.add(QueryProductDetailsParams.Product.newBuilder()
						.setProductId(id).setProductType(BillingClient.ProductType.SUBS).build());
			}
			client.queryProductDetailsAsync(
					QueryProductDetailsParams.newBuilder().setProductList(subs).build(),
					(res, list) -> {
						if (res.getResponseCode() != BillingClient.BillingResponseCode.OK) {
							cb.onError(ERROR_FAILED, res.getDebugMessage());
							return;
						}
						List<Product> out = new ArrayList<>();
						for (ProductDetails d : list) {
							detailsById.put(d.getProductId(), d);
							ProductDetails.SubscriptionOfferDetails offer = d.getSubscriptionOfferDetails().get(0);
							ProductDetails.PricingPhase phase = offer.getPricingPhases().getPricingPhaseList().get(0);
							out.add(new Product.Builder(d.getProductId(), PRODUCT_AUTO_RENEWABLE)
									.title(d.getTitle())
									.description(d.getDescription())
									.displayPrice(phase.getFormattedPrice())
									.currencyCode(phase.getPriceCurrencyCode())
									.subscription(new Subscription(
											offer.getBasePlanId(),
											new SubscriptionPeriod(PERIOD_MONTH, 1), null, null))
									.build());
						}
						cb.onSuccess(out);
					});
		}, cb::onError);
	}

	@Override
	public void purchase(Activity activity, PurchaseRequest req, TransactionCallback cb) {
		ProductDetails details = detailsById.get(req.productId);
		if (activity == null || details == null) {
			cb.onError(ERROR_FAILED, "product not loaded or no active Activity");
			return;
		}
		BillingFlowParams.ProductDetailsParams.Builder item =
				BillingFlowParams.ProductDetailsParams.newBuilder().setProductDetails(details);
		if (BillingClient.ProductType.SUBS.equals(details.getProductType())) {
			String offerToken = req.offer != null && !req.offer.id.isEmpty()
					? req.offer.id
					: details.getSubscriptionOfferDetails().get(0).getOfferToken();
			item.setOfferToken(offerToken);
		}
		BillingFlowParams.Builder flow = BillingFlowParams.newBuilder()
				.setProductDetailsParamsList(List.of(item.build()));
		if (!req.accountToken.isEmpty()) flow.setObfuscatedAccountId(req.accountToken);
		pendingPurchase = cb;
		BillingResult res = client.launchBillingFlow(activity, flow.build());
		if (res.getResponseCode() != BillingClient.BillingResponseCode.OK) {
			pendingPurchase = null;
			cb.onError(ERROR_FAILED, res.getDebugMessage());
		}
	}

	@Override
	public void currentEntitlements(TransactionsCallback cb) {
		withConnection(() -> client.queryPurchasesAsync(
				QueryPurchasesParams.newBuilder().setProductType(BillingClient.ProductType.SUBS).build(),
				(res, list) -> {
					if (res.getResponseCode() != BillingClient.BillingResponseCode.OK) {
						cb.onError(ERROR_FAILED, res.getDebugMessage());
						return;
					}
					List<Transaction> out = new ArrayList<>();
					for (Purchase p : list) {
						if (p.getPurchaseState() == Purchase.PurchaseState.PURCHASED) out.add(toTransaction(p));
					}
					cb.onSuccess(out);
				}), cb::onError);
	}

	@Override
	public void finishTransaction(String transactionId, CompletionCallback cb) {
		Purchase p = purchasesById.get(transactionId);
		if (p == null) {
			cb.onError(ERROR_NOT_FOUND, "");
			return;
		}
		if (p.isAcknowledged()) {
			cb.onSuccess();
			return;
		}
		// Use client.consumeAsync(...) instead for consumable one-time products.
		client.acknowledgePurchase(
				AcknowledgePurchaseParams.newBuilder().setPurchaseToken(p.getPurchaseToken()).build(),
				res -> {
					if (res.getResponseCode() == BillingClient.BillingResponseCode.OK) cb.onSuccess();
					else cb.onError(ERROR_FAILED, res.getDebugMessage());
				});
	}

	@Override
	public void syncPurchases(CompletionCallback cb) {
		currentEntitlements(new TransactionsCallback() {
			@Override public void onSuccess(List<Transaction> txs) { cb.onSuccess(); }
			@Override public void onError(String code, String msg) { cb.onError(code, msg); }
		});
	}

	@Override
	public void manageSubscriptions(Activity activity, CompletionCallback cb) {
		if (activity == null) {
			cb.onError(ERROR_FAILED, "no active Activity");
			return;
		}
		Uri uri = Uri.parse("https://play.google.com/store/account/subscriptions?package=" + activity.getPackageName());
		activity.startActivity(new Intent(Intent.ACTION_VIEW, uri));
		cb.onSuccess();
	}

	@Override
	public void subscriptionStatus(String groupId, SubscriptionStatusesCallback cb) {
		withConnection(() -> client.queryPurchasesAsync(
				QueryPurchasesParams.newBuilder().setProductType(BillingClient.ProductType.SUBS).build(),
				(res, list) -> {
					if (res.getResponseCode() != BillingClient.BillingResponseCode.OK) {
						cb.onError(ERROR_FAILED, res.getDebugMessage());
						return;
					}
					List<SubscriptionStatus> out = new ArrayList<>();
					for (Purchase p : list) {
						if (p.getPurchaseState() != Purchase.PurchaseState.PURCHASED) continue;
						// Play's client Purchase exposes isAutoRenewing(); fields Play does not expose stay at their zero values.
						out.add(new SubscriptionStatus.Builder(RENEWAL_SUBSCRIBED, toTransaction(p))
								.willAutoRenew(p.isAutoRenewing())
								.build());
					}
					cb.onSuccess(out);
				}), cb::onError);
	}

	private void onPurchasesUpdated(BillingResult res, List<Purchase> purchases) {
		TransactionCallback cb = pendingPurchase;
		pendingPurchase = null;
		if (res.getResponseCode() == BillingClient.BillingResponseCode.USER_CANCELED) {
			if (cb != null) cb.onError(ERROR_CANCELLED, "");
			return;
		}
		if (res.getResponseCode() != BillingClient.BillingResponseCode.OK || purchases == null) {
			if (cb != null) cb.onError(ERROR_FAILED, res.getDebugMessage());
			return;
		}
		for (Purchase p : purchases) {
			if (p.getPurchaseState() == Purchase.PurchaseState.PENDING) {
				if (cb != null) { cb.onError(ERROR_PENDING, ""); cb = null; }
				continue;
			}
			Transaction tx = toTransaction(p);
			if (cb != null) {
				cb.onSuccess(tx);
				cb = null;
			} else if (updateListener != null) {
				updateListener.onTransactionUpdate(tx);
			}
		}
	}

	private Transaction toTransaction(Purchase p) {
		String id = p.getOrderId() != null && !p.getOrderId().isEmpty() ? p.getOrderId() : p.getPurchaseToken();
		purchasesById.put(id, p);
		String accountId = p.getAccountIdentifiers() != null && p.getAccountIdentifiers().getObfuscatedAccountId() != null
				? p.getAccountIdentifiers().getObfuscatedAccountId() : "";
		return new Transaction.Builder(id, p.getProducts().get(0), PRODUCT_AUTO_RENEWABLE)
				.purchaseDateMillis(p.getPurchaseTime())
				.quantity(p.getQuantity())
				.accountToken(accountId)
				.environment("Production")
				.signed(p.getPurchaseToken()) // Send to your server for Play Developer API verification.
				// Leave false unless p.getOriginalJson() / p.getSignature() is verified against your Play license public key; only the server's Play Developer API check counts otherwise.
				.verified(false)
				.build();
	}
}
```

Register the bridge before or after starting the engine:

```java
NsgoEngine engine = new NsgoEngine(context.getApplicationContext());
engine.setBillingBridge(new PlayBillingBridge(context.getApplicationContext()));
nsgoView.attachToEngine(engine);
```

When a bridge is installed, `cx.Env().CanPurchase()` becomes `true`, and the same Go code above lists products, buys subscriptions, restores entitlements, acknowledges purchases, and receives asynchronous updates. Send `t.Signed` (Google Play's `purchaseToken`) to your server to verify with the Google Play Developer API before unlocking content and calling `cx.FinishTransaction(t.ID, nil)`.

Windows, Linux and the web report `PurchasesUnavailable`. Tests stand in for the store with `nsgotest.Products`, `PurchaseAnswer`, `Entitlements` (including `Verified: false` to test unverified-entitlement handling) and `SubscriptionStatuses`.

## Store reviews

`cx.RequestReview()` asks the App Store or Google Play for a rating prompt. The store decides whether to show it. On Android, standalone `nsgo build` APKs do not bundle Google Play SDK bytecode; an Android host app built with `nsgo build -embed` adds `com.google.android.play:review` in Gradle and keeps its classes:

```proguard
-keep class com.google.android.play.core.review.ReviewManagerFactory { *; }
-keep interface com.google.android.play.core.review.ReviewManager { *; }
-keep class com.google.android.play.core.review.ReviewInfo { *; }
-keep class com.google.android.gms.tasks.Task { *; }
-keep interface com.google.android.gms.tasks.OnCompleteListener { *; }
```

## Device attestation

Package `attest` proves to your server that requests come from your genuine binary on a genuine device: Apple App Attest (`DCAppAttestService`) and DeviceCheck (`DCDevice`) on iOS 14+, macOS 11+ and tvOS 15+, and Google Play Integrity's Standard Integrity API on Android. Check `attest.Supported(cx)` first; other targets answer `attest.ErrUnsupported`, and apps that do not import `attest` link neither framework nor bridge code.

Configure the Apple entitlement and Android Cloud project number in `nsgo.yaml`:

```yaml
apple:
  app_attest: production              # "development" or "production" (com.apple.developer.devicecheck.appattest-environment)
android:
  play_integrity_project: 123456789012 # Google Cloud project number for Play Integrity Standard API
```

On Apple platforms, generate and attest a hardware-backed key against a one-time server challenge hash, then sign each request with `attest.Assert` (or request a DeviceCheck token with `attest.DeviceToken`):

```go
attest.GenerateKey(cx, func(keyID string, err error) {
	if err != nil {
		return
	}
	challengeHash := sha256.Sum256(serverChallenge)
	attest.AttestKey(cx, keyID, challengeHash[:], func(obj []byte, err error) {
		if err == nil {
			registerKeyOnServer(keyID, obj)
		}
	})
})

reqHash := sha256.Sum256(requestBody)
attest.Assert(cx, savedKeyID, reqHash[:], func(assertion []byte, err error) {
	if err == nil {
		sendSignedRequest(savedKeyID, assertion, requestBody)
	}
})
```

On your server, import `github.com/nsgo-dev/nsgo/attest/appattest` (standard library only, no UI engine) to verify attestations and assertions against Apple's embedded App Attestation Root CA and enforce strictly increasing counters:

```go
att, err := appattest.VerifyAttestation(obj, keyID, challengeHash[:], "TEAMID.com.example.app", nil)
// Persist att.PublicKey and att.Counter (0) for keyID.

res, err := appattest.VerifyAssertion(assertion, reqHash[:], savedPubKey, "TEAMID.com.example.app", savedCounter)
// Reused counters return appattest.ErrCounterReused; persist res.Counter on success.
```

On Android, request a Play Integrity token bound to your request hash and decode it on your server with Google's Play Integrity API:

```go
attest.IntegrityToken(cx, requestHash, func(token string, err error) {
	if err == nil {
		sendRequestWithIntegrityToken(token, requestBody)
	}
})
```

Android apps using Play Integrity include `com.google.android.play:integrity` in their Gradle dependencies and keep the reflected classes when shrinking:

```proguard
-keep class com.google.android.play.core.integrity.** { *; }
-keep class com.google.android.gms.tasks.Task { *; }
-keep interface com.google.android.gms.tasks.OnCompleteListener { *; }
```

In headless tests, configure `nsgotest.App.SetAttestSupported`, `SetAttestResponses`, `SetAttestError` or `SetAttester`.
