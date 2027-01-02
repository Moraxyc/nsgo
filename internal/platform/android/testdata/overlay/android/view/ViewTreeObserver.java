package android.view;

import android.FakeSystem;
import java.util.ArrayList;
import java.util.List;

public class ViewTreeObserver {
    final List<Runnable> commits = new ArrayList<>();
    public void registerFrameCommitCallback(Runnable r) {
        FakeSystem.need(29);
        commits.add(r);
    }
}
