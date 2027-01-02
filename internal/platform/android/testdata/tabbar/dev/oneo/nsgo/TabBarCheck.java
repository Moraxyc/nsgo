package dev.oneo.nsgo;

import android.content.Context;
import android.content.res.Resources;
import android.view.Gravity;
import android.view.View;
import android.view.WindowInsets;
import android.widget.FrameLayout;
import android.widget.LinearLayout;
import android.widget.TextView;
import java.util.ArrayList;
import java.util.List;

public final class TabBarCheck {
    private static final String FOUR_TABS =
            "[{\"title\":\"Home\"},{\"title\":\"Search\"},{\"title\":\"Library\"},{\"title\":\"Settings\"}]";

    private static void check(boolean cond, String why) {
        if (!cond) throw new AssertionError(why);
    }

    private static void near(float got, float want, float eps, String why) {
        if (Math.abs(got - want) > eps) {
            throw new AssertionError(why + ": got " + got + ", want " + want);
        }
    }

    private static int measureNaturalHeight(TabBar bar) {
        int unspec = View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED);
        bar.measure(unspec, unspec);
        return bar.getMeasuredHeight();
    }

    private static TextView labelOf(TabBar bar, int index) {
        LinearLayout item = (LinearLayout) bar.getChildAt(index);
        return (TextView) item.getChildAt(1);
    }

    private static TextView badgeOf(TabBar bar, int index) {
        LinearLayout item = (LinearLayout) bar.getChildAt(index);
        FrameLayout pill = (FrameLayout) item.getChildAt(0);
        return (TextView) pill.getChildAt(1);
    }

    public static void main(String[] args) {
        final float density = 2.625f; // Pixel 6 (420 dpi)

        // 1. Cold start at fontScale 1.0 stays Material's 80 dp floor.
        Resources res1 = new Resources(density, 1.0f);
        TabBar bar1 = new TabBar(new Context(res1));
        List<Float> sizes1 = new ArrayList<>();
        bar1.setOnSizeListener(sizes1::add);
        bar1.setItems(FOUR_TABS);
        int h1Px = measureNaturalHeight(bar1);
        check(h1Px == Math.round(80f * density), "fontScale 1.0 measured px: " + h1Px);
        check(sizes1.size() == 1, "fontScale 1.0 initial onSize count: " + sizes1.size());
        near(sizes1.get(0), 80f, 0.01f, "fontScale 1.0 reported height");
        near(labelOf(bar1, 0).getTextSize(), 12f * density, 0.01f, "fontScale 1.0 label px");

        // 2. Cold start at fontScale 2.0 grows past 80 dp so scaled labels fit whole.
        Resources res2 = new Resources(density, 2.0f);
        TabBar bar2 = new TabBar(new Context(res2));
        List<Float> sizes2 = new ArrayList<>();
        bar2.setOnSizeListener(sizes2::add);
        bar2.setItems(FOUR_TABS);
        int h2Px = measureNaturalHeight(bar2);
        int expectedLabel2Px = Math.round(12f * density * 2.0f * 1.18f);
        int expectedH2Px = Math.round(12f * density) + Math.round(32f * density) + Math.round(4f * density)
                + expectedLabel2Px + Math.round(16f * density);
        check(h2Px == expectedH2Px, "fontScale 2.0 measured px: got " + h2Px + ", want " + expectedH2Px);
        check(h2Px > Math.round(80f * density), "fontScale 2.0 must grow past 80 dp");
        check(sizes2.size() == 1, "fontScale 2.0 initial onSize count: " + sizes2.size());
        near(sizes2.get(0), expectedH2Px / density, 0.01f, "fontScale 2.0 reported height");
        near(labelOf(bar2, 0).getTextSize(), 12f * density * 2.0f, 0.01f, "fontScale 2.0 label px");

        // 3. Live font-scale change 1.0 -> 2.0 -> 1.0 resizes labels, badges, bar height, and notifies core.
        int reqsBefore = bar1.getLayoutRequests();
        res1.update(density, 2.0f);
        bar1.dispatchConfigurationChanged(res1.getConfiguration());
        check(bar1.getLayoutRequests() > reqsBefore, "onConfigurationChanged must requestLayout");
        for (int i = 0; i < 4; i++) {
            near(labelOf(bar1, i).getTextSize(), 12f * density * 2.0f, 0.01f, "live 2.0 label " + i);
            near(badgeOf(bar1, i).getTextSize(), 10f * density * 2.0f, 0.01f, "live 2.0 badge " + i);
        }
        check(measureNaturalHeight(bar1) == expectedH2Px, "live 2.0 measured height");
        check(sizes1.size() == 2, "live 2.0 onSize count: " + sizes1.size());
        near(sizes1.get(1), expectedH2Px / density, 0.01f, "live 2.0 reported height");

        res1.update(density, 1.0f);
        bar1.dispatchConfigurationChanged(res1.getConfiguration());
        for (int i = 0; i < 4; i++) {
            near(labelOf(bar1, i).getTextSize(), 12f * density, 0.01f, "live 1.0 label " + i);
        }
        check(measureNaturalHeight(bar1) == Math.round(80f * density), "live 1.0 measured height");
        check(sizes1.size() == 3, "live 1.0 onSize count: " + sizes1.size());
        near(sizes1.get(2), 80f, 0.01f, "live 1.0 reported height");

        // 4. TabLabelHidden keeps the exact height labels would need at 2.0, with icons centered.
        bar2.setLabelVisibility("hidden");
        check(measureNaturalHeight(bar2) == expectedH2Px, "TabLabelHidden keeps 2.0 height");
        check(sizes2.size() == 1, "TabLabelHidden should not trigger a height jump");
        for (int i = 0; i < 4; i++) {
            LinearLayout item = (LinearLayout) bar2.getChildAt(i);
            check(labelOf(bar2, i).getVisibility() == View.GONE, "hidden label visibility " + i);
            check(item.getGravity() == Gravity.CENTER, "hidden item gravity centered " + i);
            check(item.getPaddingTop() == 0 && item.getPaddingBottom() == 0, "hidden item padding 0 " + i);
            check("Home".contentEquals(bar2.getChildAt(0).getContentDescription()), "hidden contentDescription kept");
        }

        // 5. Live font-scale change 1.0 -> 2.0 -> 1.0 while TabLabelHidden is active still updates height.
        Resources resHidden = new Resources(density, 1.0f);
        TabBar barHidden = new TabBar(new Context(resHidden));
        List<Float> hiddenSizes = new ArrayList<>();
        barHidden.setOnSizeListener(hiddenSizes::add);
        barHidden.setLabelVisibility("hidden");
        barHidden.setItems(FOUR_TABS);
        check(measureNaturalHeight(barHidden) == Math.round(80f * density), "hidden 1.0 height");
        near(hiddenSizes.get(hiddenSizes.size() - 1), 80f, 0.01f, "hidden 1.0 reported");

        resHidden.update(density, 2.0f);
        barHidden.dispatchConfigurationChanged(resHidden.getConfiguration());
        check(measureNaturalHeight(barHidden) == expectedH2Px, "hidden live 2.0 height");
        near(hiddenSizes.get(hiddenSizes.size() - 1), expectedH2Px / density, 0.01f, "hidden live 2.0 reported");
        near(labelOf(barHidden, 0).getTextSize(), 12f * density * 2.0f, 0.01f, "hidden live 2.0 label px");

        resHidden.update(density, 1.0f);
        barHidden.dispatchConfigurationChanged(resHidden.getConfiguration());
        check(measureNaturalHeight(barHidden) == Math.round(80f * density), "hidden live 1.0 height");
        near(hiddenSizes.get(hiddenSizes.size() - 1), 80f, 0.01f, "hidden live 1.0 reported");

        // 6. Navigation bar inset combines with scaled content height, not a hardcoded 80 dp floor.
        Resources resInset = new Resources(density, 2.0f);
        Context ctxInset = new Context(resInset);
        TabBar barInset = new TabBar(ctxInset);
        List<Float> insetSizes = new ArrayList<>();
        barInset.setOnSizeListener(insetSizes::add);
        barInset.setItems(FOUR_TABS);
        int navPx = Math.round(48f * density);
        View root = new View(ctxInset);
        root.setGeometryForTest(0, 2400);
        barInset.attachForTest(root, new WindowInsets(navPx), 2400 - expectedH2Px - navPx, expectedH2Px + navPx);
        barInset.getViewTreeObserver().dispatchGlobalLayout();
        check(measureNaturalHeight(barInset) == expectedH2Px + navPx, "inset + 2.0 height");
        near(insetSizes.get(insetSizes.size() - 1), (expectedH2Px + navPx) / density, 0.01f, "inset + 2.0 reported");

        // Shrinking font scale back to 1.0 preserves the navigation bar inset.
        resInset.update(density, 1.0f);
        barInset.dispatchConfigurationChanged(resInset.getConfiguration());
        int expectedH1WithNav = Math.round(80f * density) + navPx;
        check(measureNaturalHeight(barInset) == expectedH1WithNav, "inset + live 1.0 height");
        near(insetSizes.get(insetSizes.size() - 1), expectedH1WithNav / density, 0.01f, "inset + live 1.0 reported");

        System.out.println("ok");
    }
}
