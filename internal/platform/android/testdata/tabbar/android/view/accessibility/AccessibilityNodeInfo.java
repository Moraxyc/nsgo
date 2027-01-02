package android.view.accessibility;

public class AccessibilityNodeInfo {
    private CharSequence paneTitle;
    private String viewIdResourceName;

    public void setPaneTitle(CharSequence title) { paneTitle = title; }
    public CharSequence getPaneTitle() { return paneTitle; }
    public void setViewIdResourceName(String name) { viewIdResourceName = name; }
    public String getViewIdResourceName() { return viewIdResourceName; }
}
