// The system's menu for ItemPopupMenu: ArkUI's own Menu, bound to an anchor that covers the frame it opens from. It needs nothing of the page, so the SDK's Previewer can show it alone (docs/architecture/harmonyos.md).

import { SymbolGlyphModifier } from '@kit.ArkUI';
import { i18n } from '@kit.LocalizationKit';

// MenuEntrySpec is one item as marshalPopupMenu writes it: its label, the ID that reports it chosen, whether it is disabled, checkable and checked, and a submenu's sections.
export interface MenuEntrySpec {
  l: string;
  i?: number;
  d?: boolean;
  c?: boolean;
  k?: boolean;
  s?: MenuEntrySpec[][];
}

// PopupMenuSpec is a menu as marshalPopupMenu writes it: its ID, the frame it opens from in the page's points, whether the app lays out right to left, and its items split at their separators.
export interface PopupMenuSpec {
  id: number;
  x: number;
  y: number;
  w: number;
  h: number;
  rtl?: boolean;
  s: MenuEntrySpec[][];
}

// PopupMenuView shows the menu json describes, one at a time, and hides it for an empty one. It reports the item chosen, then the menu closed, the ones another took the place of included unless it came before they showed.
@Component
export struct PopupMenuView {
  @Prop @Watch('changed') json: string = '';
  chosen: (id: number) => void = () => {};
  closed: (id: number) => void = () => {};
  @State private spec: PopupMenuSpec = { id: 0, x: 0, y: 0, w: 0, h: 0, s: [] };
  @State private shown: boolean = false;
  // showing is the json spec came from, and up says its menu is on the screen: ArkUI reports nothing gone when one is hidden before.
  private showing: string = '';
  private up: boolean = false;
  // opens marks an item that holds a submenu, which ArkUI draws as any other.
  private opens: SymbolGlyphModifier = new SymbolGlyphModifier($r('sys.symbol.chevron_right')).fontColor([$r('sys.color.icon_tertiary')]);

  // changed hides the menu that shows, whose going shows the next: an anchor has one menu at a time.
  changed(): void {
    if (this.spec.id === 0) {
      this.show();
    } else if (this.up) {
      this.shown = false;
    }
  }

  private show(): void {
    this.showing = this.json;
    if (this.json === '') {
      return;
    }
    this.spec = JSON.parse(this.json) as PopupMenuSpec;
    // The anchor is laid out in its new place before the menu measures where to open from it.
    setTimeout(() => { this.shown = true; }, 0);
  }

  private appeared(): void {
    this.up = true;
    if (this.json !== this.showing) {
      this.shown = false;
    }
  }

  private gone(): void {
    const id = this.spec.id;
    this.up = false;
    this.shown = false;
    this.spec.id = 0;
    this.closed(id);
    if (this.json !== this.showing) {
      this.show();
    }
  }

  // items draws sections as groups, which ArkUI divides. Choosing an item closes the whole menu; one that holds a submenu opens it, through this same builder: a global one would have no this to build a submenu in.
  @Builder
  items(sections: MenuEntrySpec[][]) {
    Menu() {
      ForEach(sections, (section: MenuEntrySpec[]) => {
        MenuItemGroup() {
          ForEach(section, (e: MenuEntrySpec) => {
            if (e.s !== undefined) {
              MenuItem({ content: e.l, symbolEndIcon: this.opens, builder: () => { this.items(e.s ?? []) } })
                .enabled(e.d !== true)
            } else {
              MenuItem({ content: e.l })
                .enabled(e.d !== true && e.i !== undefined)
                .selectIcon(e.c === true)
                .selected(e.k === true)
                .onClick(() => { this.chosen(e.i ?? 0); })
            }
          })
        }
      })
    }
  }

  build() {
    Row()
      .width(Math.max(this.spec.w, 1))
      .height(Math.max(this.spec.h, 1))
      .position({ x: this.spec.x, y: this.spec.y })
      .hitTestBehavior(HitTestMode.None)
      .accessibilityLevel('no')
      .bindMenu(this.shown, this.items(this.spec.s), {
        // From the app's leading edge: ArkUI mirrors the placement, as it does the items, where the system reads right to left.
        placement: (this.spec.rtl === true) === i18n.isRTL(i18n.System.getSystemLocale()) ? Placement.BottomLeft : Placement.BottomRight,
        onAppear: () => { this.appeared(); },
        onDisappear: () => { this.gone(); }
      })
  }
}
