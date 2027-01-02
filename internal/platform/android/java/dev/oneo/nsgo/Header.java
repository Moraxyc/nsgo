package dev.oneo.nsgo;

import android.animation.Animator;
import android.animation.AnimatorListenerAdapter;
import android.animation.ValueAnimator;
import android.content.Context;
import android.graphics.Canvas;
import android.graphics.ColorFilter;
import android.graphics.Paint;
import android.graphics.Path;
import android.graphics.PixelFormat;
import android.graphics.Typeface;
import android.graphics.drawable.Drawable;
import android.text.TextUtils;
import android.util.TypedValue;
import android.view.ContextThemeWrapper;
import android.view.Gravity;
import android.view.Menu;
import android.view.MenuItem;
import android.view.View;
import android.view.ViewGroup;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.SearchView;
import android.widget.TextView;
import android.widget.Toolbar;
import java.io.DataInputStream;
import java.io.IOException;
import java.util.Arrays;
import java.util.function.IntFunction;

/**
 * A screen's system header, as NSH's StackBox.ScreenBox: a Material 3 top app
 * bar over the top of the screen's view. A regular bar pins a 64 dp Toolbar
 * below the status bar; a large-title bar adds an 88 dp band below the pinned
 * Toolbar holding a 28 sp headline that collapses into the 22 sp toolbar title
 * as the screen's top scroll view scrolls under it. The core keeps the stack;
 * the toolbar's arrow reports back for the screen.
 */
final class Header {
    /** Material 3's top app bar height, in points. */
    static final float BAR = HeaderLayout.BAR;
    /** Material 3's large top app bar height before it collapses, in points. */
    static final float LARGE_BAR = HeaderLayout.LARGE_BAR;

    /** The room between a left view and the title after it, in points. */
    private static final float LEADING_GAP = 8;

    /** Root header container added to the screen, carrying the bar's background and visibility. */
    final FrameLayout view;
    private final Toolbar toolbar;
    private final FrameLayout largeBand;
    private final TextView largeTitle;
    private final BackArrow arrow;
    private final float density;
    /** The bar's height and filling titleView width last reported to the engine, in points. */
    float reported;
    /** The screen insets last reported to the engine (top, right, bottom, left), in points. */
    float[] reportedInsets;
    float reportedTitleWidth;
    /** The titleView's holder, if any, and whether it fills the room between the ends. */
    private View titleHolder;
    private boolean titleFills;
    /** Whether the screen asked for a large title and trailing actions beside it, and how far it collapsed, in points. */
    private boolean large, rightWithLargeTitle;
    private View customTitle, trailing;
    /** The left view's holder, if any, which stands before the toolbar's title. */
    private View leading;
    private final int toolbarEndInset;
    private Typeface toolbarTypeface;
    private final Typeface largeTypeface;
    private HeaderFont titleFont = new HeaderFont(), largeTitleFont = new HeaderFont();
    private float collapsed, scrolled;
    private float largeHeight = HeaderLayout.COLLAPSE;
    /** The toolbar's measured bar height (at least BAR), in points. */
    private float measuredBar = BAR;
    /** The header area's height the core set, status bar included, in pixels. */
    private int full;
    /** The header area's height the core set, in points. */
    float heightPoints;

    /** The colors the core set, 0 for the theme's, and whether the bar is transparent. */
    private int background, titleColor, tint;
    private boolean transparent, backgroundOnScroll, scrolledUnder;
    /** The container's current drawn background color and running cross-fade animator, if any. */
    private int appliedBackground;
    private ValueAnimator backgroundAnim;
    /** Whether the theme's colors are the dark theme's. */
    private boolean dark;
    /** Resolved ARGB title color before collapse alpha, and the last color applied to the toolbar title. */
    private int resolvedTitleColor, lastToolbarTitleColor;
    private boolean titleColorApplied;
    /** Callbacks from the Material top app bar's expandable SearchView and optional scope chips. */
    interface SearchListener {
        void onChange(String text);
        void onSubmit(String text);
        void onCancel();
        void onScopeChange(int index);
    }

    private static final int MENU_SEARCH_ID = 0x4e534701;

    /** Last accessibility mode applied: -1 unset, 0 regular, 1 large title shown, 2 collapsed toolbar title shown. */
    private int a11yState = -1;
    private final SearchListener searchListener;
    private MenuItem searchMenuItem;
    private SearchView searchView;
    private SearchIcon searchIcon;
    private LinearLayout scopeBar;
    private boolean hasSearch, searchExpanded, searchSyncing;
    private String[] searchScopes = new String[0];
    private int selectedScope;

    Header(Context context, float density, Runnable back) {
        this(context, density, back, null);
    }

    Header(Context context, float density, Runnable back, SearchListener searchListener) {
        this.density = density;
        this.searchListener = searchListener;
        view = new FrameLayout(context) {
            @Override protected void onLayout(boolean changed, int left, int top, int right, int bottom) {
                super.onLayout(changed, left, top, right, bottom);
                placeTrailing();
            }
        };
        // Over the screen's content, which the core inserts after it, and
        // without the shadow its elevation would cast.
        view.setOutlineProvider(null);
        view.setTranslationZ(1);
        view.setClipChildren(true);

        toolbar = new Toolbar(context) {
            @Override protected void onLayout(boolean changed, int left, int top, int right, int bottom) {
                super.onLayout(changed, left, top, right, bottom);
                placeLeading();
            }
        };
        toolbarEndInset = toolbar.getContentInsetEnd();
        toolbar.setBackgroundColor(0);
        arrow = new BackArrow(density);
        toolbar.setNavigationOnClickListener(v -> back.run());
        view.addView(toolbar, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, Math.round(BAR * density), Gravity.TOP));

        largeBand = new FrameLayout(context);
        largeBand.setClipChildren(true);
        largeBand.setVisibility(View.GONE);

        largeTitle = new TextView(context);
        largeTypeface = largeTitle.getTypeface();
        largeTitle.setTextSize(TypedValue.COMPLEX_UNIT_SP, HeaderLayout.LARGE_TITLE);
        largeTitle.setSingleLine(true);
        largeTitle.setEllipsize(TextUtils.TruncateAt.END);
        largeTitle.setTextAlignment(View.TEXT_ALIGNMENT_VIEW_START);
        int padH = Math.round(HeaderLayout.LARGE_PADDING_HORIZONTAL * density);
        int padB = Math.round(HeaderLayout.LARGE_PADDING_BOTTOM * density);
        largeTitle.setPaddingRelative(padH, 0, padH, padB);
        largeBand.addView(largeTitle, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT,
                Gravity.BOTTOM | Gravity.START));
        view.addView(largeBand, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, 0, Gravity.TOP));

        scopeBar = new LinearLayout(context);
        scopeBar.setOrientation(LinearLayout.HORIZONTAL);
        scopeBar.setVisibility(View.GONE);
        int scopePadH = Math.round(12 * density);
        int scopePadV = Math.round(6 * density);
        scopeBar.setPaddingRelative(scopePadH, scopePadV, scopePadH, scopePadV);
        view.addView(scopeBar, new FrameLayout.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.TOP));
    }

    /** Whether the header is hidden: configure hides the whole of it, not only its toolbar. */
    boolean hidden() { return view.getVisibility() != View.VISIBLE; }
    boolean transparent() { return transparent; }
    boolean followsScroll() { return large || (transparent && backgroundOnScroll); }

    /** Cancels any running background cross-fade when the screen unmounts or detaches. */
    void detach() {
        if (backgroundAnim != null) {
            backgroundAnim.cancel();
            backgroundAnim = null;
        }
    }

    /** Colors the bar: the core's colors, else the light or dark theme's, as the app shows. */
    void colors(boolean dark) {
        this.dark = dark;
        Context context = new ContextThemeWrapper(view.getContext(), dark
                ? android.R.style.Theme_DeviceDefault_NoActionBar : android.R.style.Theme_DeviceDefault_Light_NoActionBar);
        int text = themeColor(context, android.R.attr.textColorPrimary, dark ? 0xffffffff : 0xff1f2328);
        resolvedTitleColor = titleColor != 0 ? Text.argb(titleColor) : text;
        largeTitle.setTextColor(resolvedTitleColor);
        int themeFill = themeColor(context, android.R.attr.colorBackground, dark ? 0xff000000 : 0xffffffff);
        int customFill = background != 0 ? Text.argb(background) : 0;
        applyBackground(HeaderLayout.backgroundColor(customFill, transparent, backgroundOnScroll, scrolledUnder, themeFill), false);
        int actionColor = tint != 0 ? Text.argb(tint) : text;
        arrow.setColor(actionColor);
        if (searchIcon != null) searchIcon.setColor(actionColor);
        styleScopeChips(resolvedTitleColor, actionColor);
        titleColorApplied = false;
        applyTitleState();
    }

    /** Updates the header container's background, optionally cross-fading over 150 ms. */
    private void applyBackground(int target, boolean animated) {
        if (backgroundAnim != null) {
            backgroundAnim.cancel();
            backgroundAnim = null;
        }
        if (!animated || appliedBackground == target || !ValueAnimator.areAnimatorsEnabled()) {
            appliedBackground = target;
            view.setBackgroundColor(target);
            return;
        }
        // Keep matching RGB when going to/from transparent (0) so the color never flashes through black.
        int from = appliedBackground == 0 ? (target & 0x00ffffff) : appliedBackground;
        int to = target == 0 ? (appliedBackground & 0x00ffffff) : target;
        ValueAnimator a = ValueAnimator.ofArgb(from, to);
        a.setDuration(150);
        a.addUpdateListener(anim -> {
            appliedBackground = (int) anim.getAnimatedValue();
            view.setBackgroundColor(appliedBackground);
        });
        a.addListener(new AnimatorListenerAdapter() {
            @Override public void onAnimationEnd(Animator animation) {
                if (backgroundAnim == a) {
                    backgroundAnim = null;
                    appliedBackground = target;
                    view.setBackgroundColor(target);
                }
            }
        });
        backgroundAnim = a;
        a.start();
    }

    private void updateScrolledBackground(boolean nowScrolled, boolean animated) {
        if (scrolledUnder == nowScrolled) return;
        scrolledUnder = nowScrolled;
        if (!transparent || !backgroundOnScroll) return;
        Context context = new ContextThemeWrapper(view.getContext(), dark
                ? android.R.style.Theme_DeviceDefault_NoActionBar : android.R.style.Theme_DeviceDefault_Light_NoActionBar);
        int themeFill = themeColor(context, android.R.attr.colorBackground, dark ? 0xff000000 : 0xffffffff);
        int customFill = background != 0 ? Text.argb(background) : 0;
        applyBackground(HeaderLayout.backgroundColor(customFill, true, true, scrolledUnder, themeFill), animated);
    }

    /**
     * Applies an ItemScreen as android.go writes it; wrap returns the
     * holder of a header view, or null.
     */
    void configure(DataInputStream in, IntFunction<View> wrap) throws IOException {
        String title = Protocol.readString(in);
        int flags = in.readUnsignedByte();
        boolean hidden = Protocol.flag(flags, 0), transparent = Protocol.flag(flags, 1);
        large = Protocol.flag(flags, 2);
        boolean canGoBack = Protocol.flag(flags, 3), backHidden = Protocol.flag(flags, 4);
        rightWithLargeTitle = Protocol.flag(flags, 7);
        // A second flags byte follows the first, which is full.
        int flags2 = in.readUnsignedByte();
        titleFills = Protocol.flag(flags2, 0);
        boolean searchPresent = Protocol.flag(flags2, 1);
        boolean backgroundOnScroll = Protocol.flag(flags2, 2);
        String backTitle = Protocol.readString(in);
        int background = in.readInt(), titleColor = in.readInt(), tint = in.readInt();
        int left = in.readInt(), right = in.readInt(), titleView = in.readInt();
        float height = in.readFloat();
        titleFont = HeaderFont.read(in);
        largeTitleFont = HeaderFont.read(in);
        String searchText = "", searchPlaceholder = "", searchTestID = "";
        boolean searchHideWhenScrolling = false;
        String[] scopes = new String[0];
        int scopeIdx = 0;
        if (searchPresent) {
            searchText = Protocol.readString(in);
            searchPlaceholder = Protocol.readString(in);
            searchHideWhenScrolling = Protocol.flag(in.readUnsignedByte(), 0);
            int scopeCount = Math.max(0, in.readInt());
            scopes = new String[scopeCount];
            for (int i = 0; i < scopeCount; i++) {
                scopes[i] = Protocol.readString(in);
            }
            scopeIdx = in.readInt();
            searchTestID = Protocol.readString(in);
        }

        this.background = background;
        this.titleColor = titleColor;
        this.tint = tint;
        this.transparent = transparent;
        this.backgroundOnScroll = backgroundOnScroll;
        if (!transparent || !backgroundOnScroll) {
            detach();
            scrolledUnder = false;
        }
        boolean hasTitleView = titleView != 0;
        if (!large) collapsed = 0;
        heightPoints = height;
        full = Math.round(height * density);

        view.setVisibility(hidden ? View.GONE : View.VISIBLE);
        String shownTitle = hasTitleView ? null : title;
        toolbar.setTitle(shownTitle);
        largeTitle.setText(title);
        largeTitleFont.apply(largeTitle, HeaderLayout.LARGE_TITLE, largeTypeface);
        styleToolbarTitle();

        boolean back = canGoBack && !backHidden;
        toolbar.setNavigationIcon(back ? arrow : null);
        toolbar.setNavigationContentDescription(back ? upDescription(backTitle) : null);
        // The header views: the core sized left and right, and a filling titleView takes MATCH_PARENT after both ends are measured so Toolbar leaves it the exact room between them.
        if (titleHolder instanceof Holder) ((Holder) titleHolder).fills = false;
        for (int i = toolbar.getChildCount() - 1; i >= 0; i--) {
            if (toolbar.getChildAt(i) instanceof Holder) toolbar.removeViewAt(i);
        }
        if (trailing != null && trailing.getParent() == view) view.removeView(trailing);
        trailing = null;
        leading = add(wrap, left, Gravity.START, false);
        if (leading != null && !hasTitleView) {
            ((Toolbar.LayoutParams) leading.getLayoutParams()).setMarginEnd(Math.round(LEADING_GAP * density));
        }
        int reserved = 0;
        if (large && rightWithLargeTitle && right != 0) {
            trailing = wrap.apply(right);
            if (trailing != null) {
                if (trailing.getParent() instanceof ViewGroup) ((ViewGroup) trailing.getParent()).removeView(trailing);
                ViewGroup.LayoutParams size = trailing.getLayoutParams();
                int width = size != null ? Math.max(1, size.width) : 1;
                int actionHeight = size != null ? Math.max(1, size.height) : 1;
                FrameLayout.LayoutParams p = new FrameLayout.LayoutParams(width, actionHeight, Gravity.TOP | Gravity.END);
                p.setMarginEnd(Math.round(12 * density));
                view.addView(trailing, p);
                reserved = width + Math.round(28 * density);
            }
        } else add(wrap, right, Gravity.END, false);
        // The title goes in last, so a filling one takes the room the ends leave.
        customTitle = titleHolder = add(wrap, titleView, Gravity.START, titleFills);
        toolbar.setContentInsetsRelative(toolbar.getContentInsetStart(), Math.max(toolbarEndInset, reserved));
        largeTitle.setPaddingRelative(Math.round(HeaderLayout.LARGE_PADDING_HORIZONTAL * density), 0,
                Math.max(Math.round(HeaderLayout.LARGE_PADDING_HORIZONTAL * density), reserved),
                Math.round(HeaderLayout.LARGE_PADDING_BOTTOM * density));

        configureSearch(searchPresent, searchText, searchPlaceholder, searchHideWhenScrolling, scopes, scopeIdx, searchTestID);

        a11yState = -1;
        colors(dark);
        collapse();
    }

    /** Configures or removes the Toolbar's expandable SearchView action and optional scope chips. */
    private void configureSearch(boolean present, String text, String placeholder, boolean hideWhenScrolling,
            String[] scopes, int scopeIdx, String testID) {
        hasSearch = present;
        Menu menu = toolbar.getMenu();
        if (!present) {
            if (menu != null && searchMenuItem != null) {
                menu.removeItem(MENU_SEARCH_ID);
            }
            searchMenuItem = null;
            searchView = null;
            searchExpanded = false;
            searchScopes = new String[0];
            selectedScope = 0;
            scopeBar.removeAllViews();
            scopeBar.setVisibility(View.GONE);
            return;
        }
        if (searchMenuItem == null && menu != null) {
            if (searchIcon == null) searchIcon = new SearchIcon(density);
            searchView = new SearchView(view.getContext());
            searchView.setOnQueryTextListener(new SearchView.OnQueryTextListener() {
                @Override public boolean onQueryTextSubmit(String query) {
                    searchView.clearFocus();
                    if (searchListener != null) searchListener.onSubmit(query != null ? query : "");
                    return true;
                }
                @Override public boolean onQueryTextChange(String newText) {
                    if (!searchSyncing && searchListener != null) {
                        searchListener.onChange(newText != null ? newText : "");
                    }
                    return true;
                }
            });
            searchMenuItem = menu.add(Menu.NONE, MENU_SEARCH_ID, Menu.NONE, placeholder.isEmpty() ? "Search" : placeholder);
            searchMenuItem.setIcon(searchIcon);
            searchMenuItem.setActionView(searchView);
            searchMenuItem.setShowAsAction(MenuItem.SHOW_AS_ACTION_ALWAYS | MenuItem.SHOW_AS_ACTION_COLLAPSE_ACTION_VIEW);
            searchMenuItem.setOnActionExpandListener(new MenuItem.OnActionExpandListener() {
                @Override public boolean onMenuItemActionExpand(MenuItem item) {
                    searchExpanded = true;
                    updateScopeBarVisibility();
                    return true;
                }
                @Override public boolean onMenuItemActionCollapse(MenuItem item) {
                    searchExpanded = false;
                    if (searchView != null && searchView.getQuery() != null && searchView.getQuery().length() > 0) {
                        searchSyncing = true;
                        searchView.setQuery("", false);
                        searchSyncing = false;
                    }
                    updateScopeBarVisibility();
                    if (searchListener != null) searchListener.onCancel();
                    return true;
                }
            });
        }
        if (searchView != null) {
            searchView.setQueryHint(placeholder.isEmpty() ? "Search" : placeholder);
            searchView.setContentDescription(placeholder.isEmpty() ? "Search" : placeholder);
            searchView.setTag(testID.isEmpty() ? null : testID);
            CharSequence cur = searchView.getQuery();
            String curText = cur != null ? cur.toString() : "";
            if (!curText.equals(text)) {
                searchSyncing = true;
                searchView.setQuery(text, false);
                searchSyncing = false;
            }
            if (!text.isEmpty() && searchMenuItem != null && !searchMenuItem.isActionViewExpanded()) {
                searchMenuItem.expandActionView();
            }
        }
        if (!Arrays.equals(searchScopes, scopes)) {
            searchScopes = scopes;
            rebuildScopeChips();
        }
        selectedScope = scopes.length == 0 ? 0 : Math.max(0, Math.min(scopeIdx, scopes.length - 1));
        updateScopeBarVisibility();
    }

    private void rebuildScopeChips() {
        scopeBar.removeAllViews();
        int padH = Math.round(12 * density);
        int padV = Math.round(4 * density);
        int gap = Math.round(6 * density);
        for (int i = 0; i < searchScopes.length; i++) {
            final int idx = i;
            TextView chip = new TextView(view.getContext());
            chip.setText(searchScopes[i]);
            chip.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13f);
            chip.setSingleLine(true);
            chip.setPaddingRelative(padH, padV, padH, padV);
            chip.setOnClickListener(v -> {
                selectedScope = idx;
                styleScopeChips(resolvedTitleColor, tint != 0 ? Text.argb(tint) : resolvedTitleColor);
                if (searchListener != null) searchListener.onScopeChange(idx);
            });
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT);
            if (i > 0) lp.setMarginStart(gap);
            scopeBar.addView(chip, lp);
        }
    }

    private void styleScopeChips(int textColor, int accentColor) {
        for (int i = 0; i < scopeBar.getChildCount(); i++) {
            View child = scopeBar.getChildAt(i);
            if (child instanceof TextView) {
                TextView chip = (TextView) child;
                boolean sel = i == selectedScope;
                chip.setTextColor(sel ? (dark ? 0xff000000 : 0xffffffff) : textColor);
                chip.setBackgroundColor(sel ? accentColor : (dark ? 0x26ffffff : 0x14000000));
            }
        }
    }

    private void updateScopeBarVisibility() {
        boolean show = hasSearch && searchScopes.length > 0 && (searchExpanded || (searchView != null && searchView.getQuery() != null && searchView.getQuery().length() > 0));
        scopeBar.setVisibility(show ? View.VISIBLE : View.GONE);
    }

    /** Collapses a large title and toggles a HeaderBackgroundOnScroll header as the scroll view at the top of the screen moves scrolled points under the header. */
    void follow(float scrolled) {
        follow(scrolled, true);
    }

    /** Updates large-title collapse and HeaderBackgroundOnScroll state, animating the background cross-fade when animated is true. */
    void follow(float scrolled, boolean animated) {
        this.scrolled = scrolled;
        if (transparent && backgroundOnScroll) {
            updateScrolledBackground(HeaderLayout.isScrolled(scrolled), animated);
        }
        if (!large) return;
        float c = HeaderLayout.collapse(true, scrolled, largeHeight);
        if (c == collapsed) return;
        collapsed = c;
        collapse();
    }

    /** Sizes the header container, pins the toolbar below the status bar, and shrinks the large-title band below it. */
    private void collapse() {
        int h = HeaderLayout.containerHeightPx(full, collapsed, density);
        ViewGroup.LayoutParams p = view.getLayoutParams();
        if (p == null) {
            view.setLayoutParams(new FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, h, Gravity.TOP));
        } else if (p.height != h) {
            p.height = h;
            view.setLayoutParams(p);
        }

        int barPx = Math.round(measuredBar * density);
        float expanded = HeaderLayout.expandedBar(large, measuredBar, largeHeight);
        int barTop = HeaderLayout.barTopPx(full, expanded, density);
        FrameLayout.LayoutParams tp = (FrameLayout.LayoutParams) toolbar.getLayoutParams();
        if (tp.height != barPx || tp.topMargin != barTop) {
            tp.height = barPx;
            tp.topMargin = barTop;
            toolbar.setLayoutParams(tp);
        }

        boolean showLarge = large;
        int bandHeight = showLarge ? HeaderLayout.largeBandHeightPx(h, barTop, barPx) : 0;
        if (bandHeight > 0) {
            int bandTop = barTop + barPx;
            FrameLayout.LayoutParams bp = (FrameLayout.LayoutParams) largeBand.getLayoutParams();
            if (bp.height != bandHeight || bp.topMargin != bandTop) {
                bp.height = bandHeight;
                bp.topMargin = bandTop;
                largeBand.setLayoutParams(bp);
            }
            if (largeBand.getVisibility() != View.VISIBLE) largeBand.setVisibility(View.VISIBLE);
        } else if (largeBand.getVisibility() != View.GONE) {
            largeBand.setVisibility(View.GONE);
        }
        if (scopeBar.getVisibility() == View.VISIBLE) {
            FrameLayout.LayoutParams sp = (FrameLayout.LayoutParams) scopeBar.getLayoutParams();
            int scopeTop = barTop + barPx + bandHeight;
            if (sp.topMargin != scopeTop) {
                sp.topMargin = scopeTop;
                scopeBar.setLayoutParams(sp);
            }
        }

        applyTitleState();
        placeTrailing();
    }

    /** Keeps the trailing view beside the headline until it reaches the pinned toolbar. */
    private void placeTrailing() {
        if (trailing == null) return;
        float expanded = HeaderLayout.expandedBar(large, measuredBar, largeHeight);
        int barTop = HeaderLayout.barTopPx(full, expanded, density);
        int padB = largeTitle.getPaddingBottom();
        int titleHeight = Math.max(largeTitle.getLineHeight(), largeTitle.getMeasuredHeight() - padB);
        int actionHeight = trailing.getLayoutParams().height;
        trailing.setTranslationY(HeaderLayout.actionTopPx(
                HeaderLayout.containerHeightPx(full, collapsed, density), barTop,
                Math.round(measuredBar * density), titleHeight, padB, actionHeight));
    }

    /** Updates the large and collapsed title opacities and accessibility visibility for the current collapse fraction. */
    private void applyTitleState() {
        boolean showLarge = large;
        float fraction = HeaderLayout.fraction(showLarge, collapsed, largeHeight);
        largeTitle.setAlpha(showLarge ? HeaderLayout.largeTitleAlpha(fraction) : 0f);
        if (customTitle != null) {
            float alpha = HeaderLayout.toolbarTitleAlpha(showLarge, fraction);
            customTitle.setAlpha(alpha);
            customTitle.setVisibility(alpha > 0 ? View.VISIBLE : View.INVISIBLE);
            customTitle.setImportantForAccessibility(alpha > 0 ? View.IMPORTANT_FOR_ACCESSIBILITY_AUTO
                    : View.IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS);
        }
        int argb = HeaderLayout.withAlpha(resolvedTitleColor, HeaderLayout.toolbarTitleAlpha(showLarge, fraction));
        if (!titleColorApplied || argb != lastToolbarTitleColor) {
            titleColorApplied = true;
            lastToolbarTitleColor = argb;
            toolbar.setTitleTextColor(argb);
        }
        int nextA11y = !showLarge ? 0 : (fraction < HeaderLayout.CROSSFADE ? 1 : 2);
        if (nextA11y != a11yState) {
            a11yState = nextA11y;
            TextView titleView = toolbarTitleView();
            if (nextA11y == 0) {
                largeTitle.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
                if (titleView != null) titleView.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_AUTO);
            } else if (nextA11y == 1) {
                largeTitle.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
                if (titleView != null) titleView.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            } else {
                largeTitle.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
                if (titleView != null) titleView.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
            }
        }
    }

    /** Toolbar lays its other children out after its own title: this swaps the left view, with the margin its room was measured with, and the title. */
    private void placeLeading() {
        TextView title = toolbarTitleView();
        if (leading == null || leading.getParent() != toolbar || title == null || customTitle != null) return;
        int room = leading.getWidth() + ((Toolbar.LayoutParams) leading.getLayoutParams()).getMarginEnd();
        if (toolbar.getLayoutDirection() == View.LAYOUT_DIRECTION_RTL) {
            if (leading.getLeft() >= title.getRight()) return;
            leading.offsetLeftAndRight(title.getRight() - leading.getRight());
            title.offsetLeftAndRight(-room);
        } else {
            if (leading.getRight() <= title.getLeft()) return;
            leading.offsetLeftAndRight(title.getLeft() - leading.getLeft());
            title.offsetLeftAndRight(room);
        }
    }

    /** Applies the compact font overrides, with Material 3's 22 sp title as the default. */
    private void styleToolbarTitle() {
        TextView titleView = toolbarTitleView();
        if (titleView != null) {
            if (toolbarTypeface == null) toolbarTypeface = titleView.getTypeface();
            titleFont.apply(titleView, HeaderLayout.TITLE, toolbarTypeface);
        }
    }

    /** Returns the Toolbar's own title TextView if created (Holders are FrameLayouts, never TextViews). */
    private TextView toolbarTitleView() {
        for (int i = 0; i < toolbar.getChildCount(); i++) {
            View child = toolbar.getChildAt(i);
            if (child instanceof TextView) return (TextView) child;
        }
        return null;
    }

    /** The bar's height as the toolbar lays its title and header views out across width pixels, in points: at least BAR, and LARGE_BAR with a large title, which the core keeps as the bar collapses. */
    float measure(int width) {
        toolbar.measure(View.MeasureSpec.makeMeasureSpec(Math.max(width, 1), View.MeasureSpec.EXACTLY),
                View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED));
        int actionHeight = trailing == null ? 0 : trailing.getLayoutParams().height;
        float bar = Math.max(BAR, Math.round(Math.max(toolbar.getMeasuredHeight(), actionHeight) / density));
        float band = HeaderLayout.COLLAPSE;
        if (large) {
            largeTitle.measure(View.MeasureSpec.makeMeasureSpec(Math.max(width, 1), View.MeasureSpec.EXACTLY),
                    View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED));
            band = Math.max(band, (float) Math.ceil(largeTitle.getMeasuredHeight() / density));
        }
        if (bar != measuredBar || band != largeHeight) {
            measuredBar = bar;
            largeHeight = band;
            collapsed = HeaderLayout.collapse(large, scrolled, largeHeight);
            collapse();
        }
        return HeaderLayout.expandedBar(large, bar, largeHeight);
    }

    /**
     * The room the toolbar left for its filling titleView during the last
     * measure, in points, or 0 when no filling titleView is set.
     */
    float titleWidth() {
        if (titleHolder == null || !titleFills) return 0;
        int w = titleHolder.getMeasuredWidth();
        return w > 0 ? w / density : 0;
    }

    private View add(IntFunction<View> wrap, int id, int gravity, boolean fills) {
        View holder = id != 0 ? wrap.apply(id) : null;
        if (holder == null) return null;
        if (holder.getParent() instanceof ViewGroup) ((ViewGroup) holder.getParent()).removeView(holder);
        int w = 1, h = 1;
        if (holder instanceof Holder) {
            Holder hh = (Holder) holder;
            hh.fills = fills;
            w = hh.width;
            h = hh.height;
        } else {
            ViewGroup.LayoutParams size = holder.getLayoutParams();
            if (size != null) {
                w = Math.max(1, size.width);
                h = Math.max(1, size.height);
            }
        }
        Toolbar.LayoutParams p = new Toolbar.LayoutParams(
                fills ? ViewGroup.LayoutParams.MATCH_PARENT : w, h,
                gravity | Gravity.CENTER_VERTICAL);
        if (gravity == Gravity.END) p.setMarginEnd(Math.round(12 * density));
        toolbar.addView(holder, p);
        return holder;
    }

    /** Font overrides written by writeHeaderFont; unset fields retain native defaults. */
    private static final class HeaderFont {
        String family = "";
        float size;
        int weight;
        boolean italic;

        static HeaderFont read(DataInputStream in) throws IOException {
            HeaderFont font = new HeaderFont();
            font.family = Protocol.readString(in);
            font.size = in.readFloat();
            font.weight = in.readUnsignedShort();
            font.italic = Protocol.flag(in.readUnsignedByte(), 0);
            return font;
        }

        void apply(TextView view, float defaultSize, Typeface defaultTypeface) {
            view.setTextSize(TypedValue.COMPLEX_UNIT_SP, size > 0 ? size : defaultSize);
            view.setTypeface(family.isEmpty() && weight == 0 && !italic ? defaultTypeface
                    : Text.typeface(family, weight > 0 ? weight : defaultTypeface != null ? defaultTypeface.getWeight() : 400, italic));
        }
    }

    /** Sizes the holder of a header view to its frame, in pixels. */
    static void size(View holder, int width, int height) {
        int w = Math.max(1, width);
        int h = Math.max(1, height);
        boolean fills = false;
        if (holder instanceof Holder) {
            Holder hh = (Holder) holder;
            hh.width = w;
            hh.height = h;
            fills = hh.fills;
        }
        int lw = fills ? ViewGroup.LayoutParams.MATCH_PARENT : w;
        ViewGroup.LayoutParams p = holder.getLayoutParams();
        if (p == null) {
            holder.setLayoutParams(new FrameLayout.LayoutParams(lw, h));
            return;
        }
        p.width = lw;
        p.height = h;
        holder.setLayoutParams(p);
    }

    /** What the arrow reads as: the label of the screen it leads back to, else the system's words. */
    private static CharSequence upDescription(String backTitle) {
        if (!backTitle.isEmpty()) return backTitle;
        android.content.res.Resources system = android.content.res.Resources.getSystem();
        int up = system.getIdentifier("action_bar_up_description", "string", "android");
        return up != 0 ? system.getString(up) : null;
    }

    private static int themeColor(Context context, int attr, int fallback) {
        TypedValue v = new TypedValue();
        if (!context.getTheme().resolveAttribute(attr, v, true)) return fallback;
        if (v.resourceId != 0) {
            try {
                return context.getColorStateList(v.resourceId).getDefaultColor();
            } catch (Exception e) {
                return fallback;
            }
        }
        return v.data;
    }

    /** Holds a header view at its frame's size, or MATCH_PARENT width when filling, where the toolbar puts it. */
    static final class Holder extends FrameLayout {
        boolean fills;
        int width = 1, height = 1;

        Holder(Context context) {
            super(context);
            setClipChildren(false);
        }
    }

    /** Material's "arrow back" icon, drawn from its path, as NSH's. */
    private static final class BackArrow extends Drawable {
        private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final Path path = new Path();
        private final int size;

        BackArrow(float density) {
            size = Math.round(24 * density);
            float s = density;
            // M20,11H7.83l5.59-5.59L12,4l-8,8 8,8 1.41-1.41L7.83,13H20v-2z
            path.moveTo(20 * s, 11 * s);
            path.lineTo(7.83f * s, 11 * s);
            path.lineTo(13.42f * s, 5.41f * s);
            path.lineTo(12 * s, 4 * s);
            path.lineTo(4 * s, 12 * s);
            path.lineTo(12 * s, 20 * s);
            path.lineTo(13.41f * s, 18.59f * s);
            path.lineTo(7.83f * s, 13 * s);
            path.lineTo(20 * s, 13 * s);
            path.close();
            setAutoMirrored(true);
        }

        void setColor(int color) {
            paint.setColor(color);
            invalidateSelf();
        }

        @Override
        public boolean onLayoutDirectionChanged(int layoutDirection) {
            invalidateSelf();
            return true;
        }

        @Override
        public void draw(Canvas canvas) {
            canvas.save();
            canvas.translate(getBounds().left, getBounds().top);
            if (isAutoMirrored() && getLayoutDirection() == View.LAYOUT_DIRECTION_RTL) {
                canvas.scale(-1, 1, size / 2f, size / 2f);
            }
            canvas.drawPath(path, paint);
            canvas.restore();
        }

        @Override
        public int getIntrinsicWidth() {
            return size;
        }

        @Override
        public int getIntrinsicHeight() {
            return size;
        }

        @Override
        public void setAlpha(int alpha) {}

        @Override
        public void setColorFilter(ColorFilter filter) {}

        @Override
        @SuppressWarnings("deprecation")
        public int getOpacity() {
            return PixelFormat.TRANSLUCENT;
        }
    }

    /** Material magnifying glass icon for the Toolbar's expandable search action. */
    private static final class SearchIcon extends Drawable {
        private final Paint paint = new Paint(Paint.ANTI_ALIAS_FLAG);
        private final int size;
        private final float density;

        SearchIcon(float density) {
            this.density = density;
            this.size = Math.round(24 * density);
            paint.setStyle(Paint.Style.STROKE);
            paint.setStrokeWidth(2f * density);
            paint.setStrokeCap(Paint.Cap.ROUND);
        }

        void setColor(int color) {
            paint.setColor(color);
            invalidateSelf();
        }

        @Override
        public void draw(Canvas canvas) {
            canvas.save();
            canvas.translate(getBounds().left, getBounds().top);
            float cx = 10.5f * density, cy = 10.5f * density, r = 6.5f * density;
            canvas.drawCircle(cx, cy, r, paint);
            canvas.drawLine(15.2f * density, 15.2f * density, 20f * density, 20f * density, paint);
            canvas.restore();
        }

        @Override
        public int getIntrinsicWidth() { return size; }

        @Override
        public int getIntrinsicHeight() { return size; }

        @Override
        public void setAlpha(int alpha) {}

        @Override
        public void setColorFilter(ColorFilter filter) {}

        @Override
        @SuppressWarnings("deprecation")
        public int getOpacity() { return PixelFormat.TRANSLUCENT; }
    }
}
