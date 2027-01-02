package android.view;

import android.content.ClipData;
import android.content.ClipDescription;

public class DragEvent {
    public static final int ACTION_DRAG_STARTED = 1, ACTION_DRAG_LOCATION = 2, ACTION_DROP = 3, ACTION_DRAG_ENDED = 4,
            ACTION_DRAG_ENTERED = 5, ACTION_DRAG_EXITED = 6;
    private final int action;
    private final float x;
    private final ClipDescription description;
    private final ClipData clip;

    public DragEvent(int action, float x, ClipDescription description, ClipData clip) {
        this.action = action;
        this.x = x;
        this.description = description;
        this.clip = clip;
    }

    public int getAction() { return action; }
    public float getX() { return x; }
    public float getY() { return 0; }
    public ClipDescription getClipDescription() { return description; }
    public ClipData getClipData() { return clip; }
}
