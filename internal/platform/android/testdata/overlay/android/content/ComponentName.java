package android.content;

public final class ComponentName {
    private final String name;
    public ComponentName(String name) { this.name = name; }
    public String getClassName() { return name; }
}
