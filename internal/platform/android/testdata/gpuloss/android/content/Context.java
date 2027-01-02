package android.content;

import android.content.pm.PackageManager;
import android.content.res.AssetManager;
import android.content.res.Resources;

public class Context {
    private final Resources resources = new Resources();
    private final AssetManager assets = new AssetManager();
    public Resources getResources() { return resources; }
    public AssetManager getAssets() { return assets; }
    public Context getApplicationContext() { return this; }
    public PackageManager getPackageManager() { return null; }
    public <T> T getSystemService(Class<T> serviceClass) { return null; }
}
