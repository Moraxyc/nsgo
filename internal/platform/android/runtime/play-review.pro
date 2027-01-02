# Retain the SDK entry points Services.java reaches by reflection and the
# Activity Android instantiates from the manifest. Keep names for Binder's
# callbacks; shrink away unrelated Google Services UI and AndroidX resources.
-dontobfuscate
-dontoptimize
-keep class com.google.android.play.core.review.** { *; }
# Keep only the framework Activity overload: AndroidX activity-result hosts
# supply their own UI and are not part of NSGo's framework-only runtime.
-keep class com.google.android.play.core.appupdate.AppUpdateManagerFactory {
    public static *** create(android.content.Context);
}
-keep interface com.google.android.play.core.appupdate.AppUpdateManager {
    public *** getAppUpdateInfo();
    public boolean startUpdateFlowForResult(com.google.android.play.core.appupdate.AppUpdateInfo, android.app.Activity, com.google.android.play.core.appupdate.AppUpdateOptions, int);
}
-keep class com.google.android.play.core.appupdate.AppUpdateInfo {
    public int updateAvailability();
    public boolean isUpdateTypeAllowed(int);
}
-keep class com.google.android.play.core.appupdate.AppUpdateOptions {
    public static *** newBuilder(int);
}
-keep class com.google.android.play.core.appupdate.AppUpdateOptions$Builder {
    public *** build();
}
-keep class com.google.android.play.core.common.PlayCoreDialogWrapperActivity { *; }
# AssetPacks.java reflects these Asset Delivery entry points.
-keep class com.google.android.play.core.assetpacks.AssetPackManagerFactory {
    public static *** getInstance(android.content.Context);
}
-keep interface com.google.android.play.core.assetpacks.AssetPackManager {
    public *** getPackLocations();
    public void registerListener(com.google.android.play.core.assetpacks.AssetPackStateUpdateListener);
    public *** fetch(java.util.List);
}
-keep class com.google.android.play.core.assetpacks.AssetPackLocation { public *; }
-keep class com.google.android.play.core.assetpacks.AssetPackState {
    public int status();
    public java.lang.String name();
}
-keep interface com.google.android.play.core.assetpacks.AssetPackStateUpdateListener { *; }
-keep interface com.google.android.play.core.listener.StateUpdatedListener {
    public void onStateUpdate(...);
}
-keep class com.google.android.gms.tasks.Task { public *; }
-keep interface com.google.android.gms.tasks.OnCompleteListener { *; }
# GoogleSignIn.java reflects these Credential Manager and Google ID entry points when supplied by an -embed Gradle host.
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
# Parcel instantiates these fields by name when values cross a Binder call.
-keepclassmembers class * implements android.os.Parcelable {
    public static final android.os.Parcelable$Creator CREATOR;
}

# These are compile-time annotations and unrelated basement UI dependencies.
-dontwarn androidx.**
-dontwarn com.google.android.gms.common.R**
-dontwarn javax.annotation.**
-dontwarn com.google.errorprone.annotations.**
-dontwarn org.checkerframework.**
