package android.content.pm;

public class PackageInfo {
    public String[] requestedPermissions;
    public static long version = 240000000;
    public long getLongVersionCode() { return version; }
}
