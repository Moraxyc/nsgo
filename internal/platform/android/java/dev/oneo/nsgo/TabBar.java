package dev.oneo.nsgo;

import android.content.Context;
import android.content.res.ColorStateList;
import android.content.res.Configuration;
import android.content.res.Resources;
import android.graphics.Bitmap;
import android.graphics.Canvas;
import android.graphics.Typeface;
import android.graphics.drawable.BitmapDrawable;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.os.Build;
import android.util.TypedValue;
import android.text.TextUtils;
import android.util.Base64;
import android.view.Gravity;
import android.view.View;
import android.view.ViewTreeObserver;
import android.view.WindowInsets;
import android.view.accessibility.AccessibilityEvent;
import android.view.accessibility.AccessibilityNodeInfo;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;
import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

/**
 * core.TabBar's view, as NSH's TabBarComponent: Material 3's navigation
 * bar drawn with framework views, in its baseline colors for the
 * appearance shown and the selected tab in the theme's accent. Each tab is an icon in an active indicator over its
 * label; a press selects it at once and tells the listener. Native
 * components build it by reflection, so its constructor, setters and
 * listener are public.
 */
public final class TabBar extends LinearLayout {
    /** Hears the tab the user chose, by index. */
    public interface OnChangeListener {
        void onChange(int index);
    }

    /** Reports the bar's natural height in points to the Go layout. */
    public interface OnSizeListener {
        void onSize(float height);
    }

    private static final float MIN_HEIGHT_DP = 80;
    private static final float TOP_PADDING_DP = 12;
    private static final float BOTTOM_PADDING_DP = 16;
    private static final float PILL_WIDTH_DP = 64;
    private static final float PILL_HEIGHT_DP = 32;
    private static final float ICON_SIZE_DP = 24;
    private static final float LABEL_TOP_MARGIN_DP = 4;
    private static final float LABEL_TEXT_SP = 12;
    private static final float BADGE_TEXT_SP = 10;

    private OnChangeListener listener;
    private OnSizeListener sizeListener;
    private int selected;
    private JSONArray renderedItems = new JSONArray();
    private String label = "";
    /** When true, tabs show centered icons alone while keeping titles on contentDescription for TalkBack. */
    private boolean labelsHidden;
    /** The theme's accent as ARGB (0: none): the selected tab's icon, label and indicator. */
    private int tint;
    private int background;
    private int inactive;
    private int indicator;
    private int activeContent;
    private int badgeColor = 0xffb3261e;
    private JSONArray badges = new JSONArray();
    private float density;
    /** The pixels of this bar over the system's navigation bar, kept clear as bottom padding. */
    private int bottomInset;
    /** Last natural height reported through sizeListener, in points, or -1 before the first report. */
    private float reportedHeight = -1;
    /** Runs after every layout pass of the window, so a move of the bar or of any ancestor updates the overlap; padding changed there takes effect on the next pass instead of re-entering this one. */
    private final ViewTreeObserver.OnGlobalLayoutListener placement = this::updateNavigationInset;

    public TabBar(Context context) {
        super(context);
        density = context.getResources().getDisplayMetrics().density;
        setOrientation(HORIZONTAL);
        setBackgroundColor(night() ? 0xff211f26 : 0xfff3edf7);
    }

    /**
     * At least Material's 80 dp tall, growing for scaled labels, as wide as it
     * is placed: measured with no width of its own, it asks for its height
     * alone.
     */
    @Override
    protected void onMeasure(int widthSpec, int heightSpec) {
        int height = MeasureSpec.getMode(heightSpec) == MeasureSpec.EXACTLY
                ? MeasureSpec.getSize(heightSpec)
                : naturalHeight();
        int width = MeasureSpec.getMode(widthSpec) == MeasureSpec.UNSPECIFIED ? 0 : MeasureSpec.getSize(widthSpec);
        super.onMeasure(MeasureSpec.makeMeasureSpec(width, MeasureSpec.EXACTLY),
                MeasureSpec.makeMeasureSpec(height, MeasureSpec.EXACTLY));
    }

    @Override
    protected void onConfigurationChanged(Configuration newConfig) {
        super.onConfigurationChanged(newConfig);
        float nextDensity = getContext().getResources().getDisplayMetrics().density;
        boolean densityChanged = nextDensity != density;
        if (densityChanged) {
            density = nextDensity;
        }
        for (int i = 0; i < getChildCount(); i++) {
            LinearLayout item = (LinearLayout) getChildAt(i);
            if (densityChanged) {
                applyTabDensity(item);
            }
            FrameLayout pill = (FrameLayout) item.getChildAt(0);
            TextView badge = (TextView) pill.getChildAt(1);
            badge.setTextSize(TypedValue.COMPLEX_UNIT_SP, BADGE_TEXT_SP);
            badge.forceLayout();
            TextView label = (TextView) item.getChildAt(1);
            label.setTextSize(TypedValue.COMPLEX_UNIT_SP, LABEL_TEXT_SP);
            label.forceLayout();
        }
        if (densityChanged) {
            showBadges();
        }
        setBackgroundColor(background != 0 ? background : (night() ? 0xff211f26 : 0xfff3edf7));
        restyle();
        requestLayout();
        reportSize();
    }

    public void setOnChangeListener(OnChangeListener l) {
        listener = l;
    }

    public void setOnSizeListener(OnSizeListener l) {
        sizeListener = l;
        reportedHeight = -1;
    }

    @Override
    protected void onAttachedToWindow() {
        super.onAttachedToWindow();
        getViewTreeObserver().addOnGlobalLayoutListener(placement);
    }

    @Override
    protected void onDetachedFromWindow() {
        getViewTreeObserver().removeOnGlobalLayoutListener(placement);
        super.onDetachedFromWindow();
    }

    /** Makes the tabs from titles, resource icons and optional base64 canvas drawings. */
    public void setItems(String json) {
        JSONArray items;
        try {
            items = new JSONArray(json);
        } catch (JSONException e) {
            return;
        }
        if (updateItems(items)) {
            renderedItems = items;
            restyle();
            // A retitled tab's description carries its badge announcement again.
            showBadges();
            reportSize();
            return;
        }
        removeAllViews();
        renderedItems = items;
        for (int i = 0; i < items.length(); i++) {
            JSONObject tab = items.optJSONObject(i);
            if (tab == null) continue;
            addView(tab(i, tab.optString("title"), icon(tab), tab.optString("testID")),
                    new LayoutParams(0, LayoutParams.MATCH_PARENT, 1));
        }
        restyle();
        showBadges();
        reportSize();
    }

    /** Updates titles and test IDs without replacing the tabs that have the same icons, whose colors restyle sets. */
    private boolean updateItems(JSONArray items) {
        if (items.length() != getChildCount() || items.length() != renderedItems.length()) return false;
        for (int i = 0; i < items.length(); i++) {
            JSONObject before = renderedItems.optJSONObject(i), after = items.optJSONObject(i);
            if (before == null || after == null || !before.optString("icon").equals(after.optString("icon"))
                    || !before.optString("drawing").equals(after.optString("drawing"))) {
                return false;
            }
        }
        for (int i = 0; i < items.length(); i++) {
            JSONObject before = renderedItems.optJSONObject(i), after = items.optJSONObject(i);
            String title = after.optString("title");
            LinearLayout item = (LinearLayout) getChildAt(i);
            TextView label = (TextView) item.getChildAt(1);
            if (!title.contentEquals(label.getText())) {
                label.setText(title);
                item.setContentDescription(title);
            }
            String testID = after.optString("testID");
            if (!testID.equals(before.optString("testID"))) {
                applyTestID(item, testID);
            }
        }
        return true;
    }

    public void setLabel(String title) {
        label = title == null ? "" : title;
        sendAccessibilityEvent(AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED);
    }

    @Override
    public void onInitializeAccessibilityNodeInfo(AccessibilityNodeInfo info) {
        super.onInitializeAccessibilityNodeInfo(info);
        if (!label.isEmpty()) info.setPaneTitle(label);
    }

    public void setSelectedIndex(int index) {
        selected = index;
        restyle();
    }

    /** Hides or shows each tab's label while keeping the bar's height and TalkBack titles. */
    public void setLabelVisibility(String visibility) {
        boolean hidden = "hidden".equals(visibility);
        if (hidden == labelsHidden) return;
        labelsHidden = hidden;
        for (int i = 0; i < getChildCount(); i++) {
            applyTabLabelVisibility((LinearLayout) getChildAt(i));
        }
    }

    private void applyTabLabelVisibility(LinearLayout item) {
        TextView titleView = (TextView) item.getChildAt(1);
        titleView.setVisibility(labelsHidden ? GONE : VISIBLE);
        item.setPadding(0, labelsHidden ? 0 : dp(TOP_PADDING_DP), 0, labelsHidden ? 0 : dp(BOTTOM_PADDING_DP));
    }

    private void applyTabDensity(LinearLayout item) {
        applyTabLabelVisibility(item);
        FrameLayout pill = (FrameLayout) item.getChildAt(0);
        ((GradientDrawable) pill.getBackground()).setCornerRadius(dp(16));
        LayoutParams pillParams = (LayoutParams) pill.getLayoutParams();
        pillParams.width = dp(PILL_WIDTH_DP);
        pillParams.height = dp(PILL_HEIGHT_DP);
        pill.setLayoutParams(pillParams);
        ImageView image = (ImageView) pill.getChildAt(0);
        FrameLayout.LayoutParams imageParams = (FrameLayout.LayoutParams) image.getLayoutParams();
        imageParams.width = dp(ICON_SIZE_DP);
        imageParams.height = dp(ICON_SIZE_DP);
        image.setLayoutParams(imageParams);
        TextView badge = (TextView) pill.getChildAt(1);
        badge.setMaxWidth(dp(50));
        TextView label = (TextView) item.getChildAt(1);
        LayoutParams labelParams = (LayoutParams) label.getLayoutParams();
        labelParams.topMargin = dp(LABEL_TOP_MARGIN_DP);
        label.setLayoutParams(labelParams);
    }

    /** Takes the theme's accent as ARGB, 0 for Material's colors. */
    public void setTint(long argb) {
        tint = (int) argb;
        restyle();
    }

    public void setBackground(long argb) {
        background = (int) argb;
        setBackgroundColor(background != 0 ? background : (night() ? 0xff211f26 : 0xfff3edf7));
    }

    public void setInactive(long argb) { inactive = (int) argb; restyle(); }
    public void setIndicator(long argb) { indicator = (int) argb; restyle(); }
    public void setActiveContent(long argb) { activeContent = (int) argb; restyle(); }

    public void setBadgeColor(long argb) {
        badgeColor = argb == 0 ? 0xffb3261e : (int) argb;
        showBadges();
    }

    /** Badge updates leave the tab views and their focus in place. */
    public void setBadges(String json) {
        try {
            badges = new JSONArray(json);
        } catch (JSONException e) {
            badges = new JSONArray();
        }
        showBadges();
    }

    private void showBadges() {
        for (int i = 0; i < getChildCount(); i++) {
            LinearLayout item = (LinearLayout) getChildAt(i);
            FrameLayout pill = (FrameLayout) item.getChildAt(0);
            TextView mark = (TextView) pill.getChildAt(1);
            TextView title = (TextView) item.getChildAt(1);
            JSONObject badge = badges.optJSONObject(i);
            String text = badge == null ? "" : badge.optString("text");
            boolean dot = text.isEmpty() && badge != null && badge.optBoolean("dot");
            String announcement = badge == null ? "" : badge.optString("announcement");
            item.setContentDescription(announcement.isEmpty() ? title.getText() : title.getText() + ", " + announcement);
            mark.setText(text);
            mark.setVisibility(dot || !text.isEmpty() ? VISIBLE : GONE);
            if (mark.getVisibility() == GONE) continue;
            int size = dp(dot ? 6 : 16);
            mark.setMinWidth(size);
            mark.setPadding(dp(dot ? 0 : 4), 0, dp(dot ? 0 : 4), 0);
            GradientDrawable shape = (GradientDrawable) mark.getBackground();
            shape.setColor(badgeColor);
            shape.setCornerRadius(size / 2f);
            FrameLayout.LayoutParams lp = (FrameLayout.LayoutParams) mark.getLayoutParams();
            lp.width = dot ? size : LayoutParams.WRAP_CONTENT;
            lp.height = size;
            lp.setMarginEnd(dp(dot ? 16 : 10));
            mark.setLayoutParams(lp);
        }
    }

    private static void applyTestID(View item, String testID) {
        boolean empty = testID == null || testID.isEmpty();
        item.setTag(empty ? null : testID);
        item.setAccessibilityDelegate(empty ? null : new View.AccessibilityDelegate() {
            @Override
            public void onInitializeAccessibilityNodeInfo(View host, AccessibilityNodeInfo info) {
                super.onInitializeAccessibilityNodeInfo(host, info);
                info.setViewIdResourceName(testID);
            }
        });
    }

    private View tab(int index, String title, Drawable icon, String testID) {
        LinearLayout item = new LinearLayout(getContext());
        item.setOrientation(VERTICAL);
        item.setGravity(Gravity.CENTER);
        item.setPadding(0, dp(TOP_PADDING_DP), 0, dp(BOTTOM_PADDING_DP));
        FrameLayout pill = new FrameLayout(getContext());
        GradientDrawable shape = new GradientDrawable();
        shape.setCornerRadius(dp(16));
        pill.setBackground(shape);
        ImageView image = new ImageView(getContext());
        if (icon != null) image.setImageDrawable(icon.mutate());
        pill.addView(image, new FrameLayout.LayoutParams(dp(ICON_SIZE_DP), dp(ICON_SIZE_DP), Gravity.CENTER));
        TextView badge = new TextView(getContext());
        badge.setBackground(new GradientDrawable());
        badge.setTextColor(0xffffffff);
        badge.setTextSize(TypedValue.COMPLEX_UNIT_SP, BADGE_TEXT_SP);
        badge.setGravity(Gravity.CENTER);
        badge.setIncludeFontPadding(false);
        badge.setSingleLine(true);
        badge.setMaxWidth(dp(50));
        badge.setEllipsize(TextUtils.TruncateAt.END);
        badge.setImportantForAccessibility(IMPORTANT_FOR_ACCESSIBILITY_NO);
        badge.setVisibility(GONE);
        pill.addView(badge, new FrameLayout.LayoutParams(0, 0, Gravity.TOP | Gravity.END));
        item.addView(pill, new LayoutParams(dp(PILL_WIDTH_DP), dp(PILL_HEIGHT_DP)));
        TextView label = new TextView(getContext());
        label.setText(title);
        label.setTextSize(TypedValue.COMPLEX_UNIT_SP, LABEL_TEXT_SP);
        label.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        label.setIncludeFontPadding(false);
        label.setSingleLine(true);
        label.setGravity(Gravity.CENTER);
        LayoutParams lp = new LayoutParams(LayoutParams.WRAP_CONTENT, LayoutParams.WRAP_CONTENT);
        lp.topMargin = dp(LABEL_TOP_MARGIN_DP);
        item.addView(label, lp);
        applyTabLabelVisibility(item);
        item.setContentDescription(title);
        applyTestID(item, testID);
        item.setClickable(true);
        item.setOnClickListener(v -> {
            setSelectedIndex(index);
            if (listener != null) listener.onChange(index);
        });
        return item;
    }

    /** The drawable the icon names, else the SVG's drawing rendered at screen density for ImageView to tint. */
    private Drawable icon(JSONObject tab) {
        // A name shared with iOS, such as an SF Symbol's, names no drawable here, so the SVG stands in for it.
        Drawable resource = drawable(tab.optString("icon"));
        if (resource != null) return resource;
        String drawing = tab.optString("drawing");
        if (drawing.isEmpty()) return null;
        byte[] ops = Base64.decode(drawing, Base64.DEFAULT);
        int size = Math.max(1, dp(24));
        Bitmap bitmap = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888);
        Canvas canvas = new Canvas(bitmap);
        canvas.scale(size / 24f, size / 24f);
        CanvasNode.play(canvas, 24, 24, ops);
        return new BitmapDrawable(getResources(), bitmap);
    }

    /** Colors each tab as selected or not, its icon in the color of its own where it has one. */
    private void restyle() {
        boolean night = night();
        int idle = night ? 0xffcac4d0 : 0xff49454f;
        int indicator = night ? 0xff4a4458 : 0xffe8def8;
        int activeIcon = night ? 0xffe8def8 : 0xff1d192b;
        int activeLabel = night ? 0xffe6e0e9 : 0xff1d1b20;
        if (inactive != 0) idle = inactive;
        if (tint != 0) {
            // The icon and label in the accent, over a faint pill of it.
            indicator = (tint & 0x00ffffff) | (((tint >>> 24) * 0x1f / 0xff) << 24);
            activeIcon = tint;
            activeLabel = tint;
        }
        if (this.indicator != 0) indicator = this.indicator;
        if (activeContent != 0) {
            activeIcon = activeContent;
            activeLabel = activeContent;
        }
        for (int i = 0; i < getChildCount(); i++) {
            LinearLayout item = (LinearLayout) getChildAt(i);
            boolean on = i == selected;
            item.setSelected(on);
            FrameLayout pill = (FrameLayout) item.getChildAt(0);
            ((GradientDrawable) pill.getBackground()).setColor(on ? indicator : 0);
            JSONObject tab = renderedItems.optJSONObject(i);
            int own = tab == null ? 0 : (int) tab.optLong("iconColor");
            ((ImageView) pill.getChildAt(0)).setImageTintList(ColorStateList.valueOf(own != 0 ? own : on ? activeIcon : idle));
            TextView label = (TextView) item.getChildAt(1);
            label.setTextColor(on ? activeLabel : idle);
        }
    }

    /** The drawable an icon names: "android:name" the system's, else the app's. */
    private Drawable drawable(String name) {
        if (name == null || name.isEmpty()) return null;
        Resources res = getContext().getResources();
        int id;
        if (name.startsWith("android:")) {
            res = Resources.getSystem();
            id = res.getIdentifier(name.substring(8), "drawable", "android");
        } else {
            id = res.getIdentifier(name, "drawable", getContext().getPackageName());
        }
        if (id == 0) return null;
        try {
            return res.getDrawable(id, null);
        } catch (Resources.NotFoundException e) {
            return null;
        }
    }

    /** Keeps only the part of this bar under navigation clear, never the IME. */
    private void updateNavigationInset() {
        if (!isAttachedToWindow()) return;
        View root = getRootView();
        WindowInsets in = getRootWindowInsets();
        int inset = 0;
        if (in != null && root.getHeight() > 0) {
            int nav = Build.VERSION.SDK_INT >= 30 ? in.getInsets(WindowInsets.Type.navigationBars()).bottom
                    : Math.min(in.getSystemWindowInsetBottom(), in.getStableInsetBottom());
            int[] at = new int[2], window = new int[2];
            getLocationInWindow(at);
            root.getLocationInWindow(window);
            int bottom = window[1] + root.getHeight();
            inset = Math.max(0, Math.min(nav, at[1] + getHeight() - (bottom - nav)));
        }
        if (inset == bottomInset) return;
        bottomInset = inset;
        setPadding(0, 0, 0, inset);
        reportSize();
    }

    /**
     * The bar's content height in pixels: Material's 80 dp floor, growing so
     * every scaled label stays whole and keeping that height while labels are
     * hidden so the layout above does not move.
     */
    private int contentHeight() {
        int maxLabel = 0;
        int unspec = MeasureSpec.makeMeasureSpec(0, MeasureSpec.UNSPECIFIED);
        for (int i = 0; i < getChildCount(); i++) {
            LinearLayout item = (LinearLayout) getChildAt(i);
            TextView label = (TextView) item.getChildAt(1);
            label.measure(unspec, unspec);
            maxLabel = Math.max(maxLabel, label.getMeasuredHeight());
        }
        int needed = dp(TOP_PADDING_DP) + dp(PILL_HEIGHT_DP) + dp(LABEL_TOP_MARGIN_DP) + maxLabel + dp(BOTTOM_PADDING_DP);
        return Math.max(dp(MIN_HEIGHT_DP), needed);
    }

    private int naturalHeight() {
        return contentHeight() + bottomInset;
    }

    private void reportSize() {
        if (sizeListener == null) return;
        float height = naturalHeight() / density;
        if (height == reportedHeight) return;
        reportedHeight = height;
        sizeListener.onSize(height);
    }

    private boolean night() {
        int mode = getContext().getResources().getConfiguration().uiMode & Configuration.UI_MODE_NIGHT_MASK;
        return mode == Configuration.UI_MODE_NIGHT_YES;
    }

    private int dp(float v) {
        return Math.round(v * density);
    }
}
