package android.content;

public final class ComponentName {
    private final String name;
    public ComponentName(Context c, Class<?> type) { name = type.getName(); }
    public ComponentName(String pkg, String cls) { name = pkg + "/" + cls; }
    public ComponentName(String name) { this.name = name; }
    @Override public String toString() { return name; }
    @Override public boolean equals(Object o) { return o instanceof ComponentName c && c.name.equals(name); }
    @Override public int hashCode() { return name.hashCode(); }
}
