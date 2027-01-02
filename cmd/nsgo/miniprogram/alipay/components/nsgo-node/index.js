// One view of the app at the frame NSGo laid it out at, as WeChat's
// nsgo-node is, for Alipay: what the user does with it goes to the page
// through the onNsgo prop each parent hands its children, [name, id,
// ...]. Every view binds every handler, as Alipay names them statically;
// an event bubbling up is kept by the innermost view that takes it.
// Keyframes run through render-layer CSS transitions stepped across the
// keyframe offsets, and scroll views report drags once touch movement or
// scrolling starts along their scroll axis.

// The phases of a touch event, as Go numbers them.
const pixels = require('../../nsgo/pixels.js')
const video = require('../../nsgo/video.js')
const PHASES = { touchstart: 0, touchmove: 1, touchend: 2, touchcancel: 3 }

function alipayAPI() {
  /* global my */
  return typeof my !== 'undefined' ? my : null
}
const DRAG_SLOP = 4
const FRAME_MS = 16

let lastTouchSeq = null
let lastTouchComp = null
let touchMoveTimer = null
let pendingTouchMove = null

function flushPendingTouchMove() {
  if (touchMoveTimer != null) {
    clearTimeout(touchMoveTimer)
    touchMoveTimer = null
  }
  const pending = pendingTouchMove
  pendingTouchMove = null
  if (pending && pending.comp && !pending.comp.isDetached) {
    pending.comp.send(...pending.args)
  }
}

// A touch event's fingers as Go reads them: [id, x, y, force] each, in page
// points, force 0 where the screen senses none.
const fingers = (list) =>
  Array.prototype.map.call(list || [], (t) => [
    t.identifier,
    t.pageX != null ? t.pageX : t.clientX,
    t.pageY != null ? t.pageY : t.clientY,
    t.force > 0 ? t.force : 0,
  ])

// The time of the event of each kind a view kept last, so the views it
// bubbles through further out leave it.
const kept = {}

const keep = (kind, e) => {
  if (kept[kind] === e.timeStamp) return false
  kept[kind] = e.timeStamp
  return true
}

const point = (e) => {
  const d = e.detail || {}
  const t = (e.changedTouches && e.changedTouches[0]) || (e.touches && e.touches[0]) || {}
  return [d.pageX != null ? d.pageX : d.x != null ? d.x : t.pageX, d.pageY != null ? d.pageY : d.y != null ? d.y : t.pageY]
}

const touchPoint = (e) => {
  const t = (e && e.touches && e.touches[0]) || (e && e.changedTouches && e.changedTouches[0])
  if (!t) return null
  const x = t.pageX != null ? t.pageX : t.clientX
  const y = t.pageY != null ? t.pageY : t.clientY
  return x != null && y != null ? [x, y] : null
}

function frameStyle(f) {
  let css = ''
  if (f.opacity != null) css += 'opacity:' + f.opacity + ';'
  const tf = []
  if (f.translateX != null) {
    tf.push('translateX(' + (typeof f.translateX === 'number' ? f.translateX + 'px' : f.translateX) + ')')
  }
  if (f.translateY != null) {
    tf.push('translateY(' + (typeof f.translateY === 'number' ? f.translateY + 'px' : f.translateY) + ')')
  }
  if (f.rotate != null) tf.push('rotate(' + f.rotate + 'deg)')
  if (f.scale != null) {
    tf.push(Array.isArray(f.scale) ? 'scale(' + f.scale[0] + ',' + f.scale[1] + ')' : 'scale(' + f.scale + ',' + f.scale + ')')
  }
  if (tf.length > 0) css += 'transform:' + tf.join(' ') + ';'
  return css
}

Component({
  data: { kaStyle: '', roVal: null },
  props: { node: null, onNsgo: () => {} },
  didMount() {
    const n = this.props.node
    this.syncReadonly(n)
    if (n && n.ka) this.keyframes(n.ka)
    if (n && n.px) this.bindPixels()
    if (n && n.vc) this.videoCommand(n.vc)
  },
  didUpdate() {
    const n = this.props.node
    this.syncReadonly(n)
    this.keyframes(n ? n.ka : null)
    this.syncPixels(n)
    if (n && n.vc) this.videoCommand(n.vc)
  },
  didUnmount() {
    this.isDetached = true
    this.roRevertSeq = (this.roRevertSeq || 0) + 1
    this.unbindPixels()
    this.stopKeyframes(false)
    this.touchDown = false
    this.dragOrigin = null
    this.dragging = false
    if (this.scrollTimer) {
      clearTimeout(this.scrollTimer)
      this.scrollTimer = null
    }
    if (this.scrollFrameTimer) {
      clearTimeout(this.scrollFrameTimer)
      this.scrollFrameTimer = null
    }
    this.pendingScroll = null
    if (pendingTouchMove && pendingTouchMove.comp === this) {
      pendingTouchMove = null
    }
    if (this.keyboardHeight > 0) {
      this.keyboardHeight = 0
      this.send('keyboard', 0, 0, 0.25)
    }
  },
  methods: {
    syncPixels(n) {
      if (!n || !n.px) {
        this.unbindPixels()
        return
      }
      const tc = !!n.tc
      if (this.pixelBinding && this.pixelBinding.id === n.id && this.pixelBinding.tc === tc) return
      this.bindPixels(true)
    },
    onPixelReady() {
      const n = this.props.node
      if (!n || !n.px || this.isDetached) return
      this.bindPixels(true)
    },
    bindPixels(force) {
      const n = this.props.node || {}
      const { id, px } = n
      const tc = !!n.tc
      if (!px || this.isDetached) {
        this.unbindPixels()
        return
      }
      if (!force && this.pixelBinding && this.pixelBinding.id === id && this.pixelBinding.tc === tc) return
      const prev = this.pixelBinding
      if (prev && (prev.id !== id || prev.tc !== tc)) this.unbindPixels()
      const kept = this.pixelBinding && this.pixelBinding.id === id && this.pixelBinding.tc === tc ? this.pixelBinding.canvas : null
      const binding = { id, tc, canvas: kept }
      this.pixelBinding = binding
      const queried =
        typeof pixels.queryCanvas === 'function' &&
        pixels.queryCanvas(this, '#nsgo-px-' + id, alipayAPI(), true, (canvas) => {
          if (this.isDetached || this.pixelBinding !== binding) return
          if (canvas) {
            if (binding.canvas !== canvas) {
              if (binding.canvas && typeof pixels.detach === 'function') pixels.detach(id, binding.canvas)
              if (pixels.attach(id, canvas)) binding.canvas = canvas
              else {
                binding.canvas = null
                this.pixelBinding = null
              }
            }
          } else if (!binding.canvas) {
            this.pixelBinding = null
          }
        })
      if (!queried && !binding.canvas) this.pixelBinding = null
    },
    unbindPixels() {
      const binding = this.pixelBinding
      if (binding && binding.canvas && typeof pixels.detach === 'function') {
        pixels.detach(binding.id, binding.canvas)
      }
      this.pixelBinding = null
    },
    send(...detail) {
      this.props.onNsgo(detail)
    },
    // A child's event, on its way to the page.
    onNsgo(detail) {
      this.props.onNsgo(detail)
    },
    id() {
      return this.props.node.id
    },
    onTap(e) {
      if (this.props.node.p && keep('tap', e)) this.send('tap', this.id(), ...point(e))
    },
    onLongPress(e) {
      if (this.props.node.lp && keep('longpress', e)) this.send('longpress', this.id(), ...point(e))
    },
    onTouch(e) {
      const n = this.props.node
      const phase = PHASES[String(e.type).toLowerCase()]
      if (phase == null) return
      if (n.io && (phase === 0 || phase >= 2) && keep('press' + phase, e)) {
        this.send(phase === 0 ? 'pressin' : 'pressout', this.id(), ...point(e))
      }
      if (!n.tf) return
      const seq = Math.round(e.timeStamp * 4) + phase
      if (seq === lastTouchSeq && this !== lastTouchComp) return
      lastTouchSeq = seq
      lastTouchComp = this
      const args = ['touch', this.id(), seq, phase, fingers(e.changedTouches), fingers(e.touches), e.timeStamp]
      if (phase === 1) {
        if (touchMoveTimer == null) {
          this.send(...args)
          touchMoveTimer = setTimeout(() => {
            touchMoveTimer = null
            if (pendingTouchMove) flushPendingTouchMove()
          }, FRAME_MS)
        } else {
          pendingTouchMove = { comp: this, args }
        }
        return
      }
      if (pendingTouchMove) flushPendingTouchMove()
      else if (touchMoveTimer != null) {
        clearTimeout(touchMoveTimer)
        touchMoveTimer = null
      }
      this.send(...args)
    },
    flushPendingScroll() {
      if (this.scrollFrameTimer) {
        clearTimeout(this.scrollFrameTimer)
        this.scrollFrameTimer = null
      }
      const pending = this.pendingScroll
      this.pendingScroll = null
      if (pending && !this.isDetached) this.send('scroll', pending[0], pending[1], pending[2])
    },
    onScroll(e) {
      const id = this.id()
      const n = this.props.node
      if (this.touchDown && !this.dragging && !(n && n.sc && n.sc.off)) {
        this.dragging = true
        this.send('dragstart', id)
      }
      if (!this.scrollFrameTimer) {
        this.send('scroll', id, e.detail.scrollLeft, e.detail.scrollTop)
        this.scrollFrameTimer = setTimeout(() => {
          this.scrollFrameTimer = null
          if (this.pendingScroll && !this.isDetached) {
            const p = this.pendingScroll
            this.pendingScroll = null
            this.send('scroll', p[0], p[1], p[2])
          }
        }, FRAME_MS)
      } else {
        this.pendingScroll = [id, e.detail.scrollLeft, e.detail.scrollTop]
      }
      // Scroll views report no end: one comes 150 ms after the last move.
      if (this.scrollTimer) clearTimeout(this.scrollTimer)
      this.scrollTimer = setTimeout(() => {
        this.scrollTimer = null
        this.flushPendingScroll()
        this.send('scrollend', id)
      }, 150)
    },
    // Alipay's scroll views have no enhanced dragstart/dragend events:
    // track touch down/move/end against the scroll axis and onScroll so
    // taps, disabled scroll views and cross-axis drags do not report drags.
    onScrollTouchStart(e) {
      const n = this.props.node
      if (!(n && n.sc && n.sc.off) && !this.touchDown) {
        this.touchDown = true
        this.dragging = false
        this.dragOrigin = touchPoint(e)
      }
      this.onTouch(e)
    },
    onScrollTouchMove(e) {
      const n = this.props.node
      if (this.dragging) {
        keep('scrollDrag', e)
      } else if (this.touchDown && !(n && n.sc && n.sc.off)) {
        const pt = touchPoint(e)
        if (!this.dragOrigin) this.dragOrigin = pt
        if (pt && this.dragOrigin) {
          const dx = Math.abs(pt[0] - this.dragOrigin[0])
          const dy = Math.abs(pt[1] - this.dragOrigin[1])
          const horiz = !!(n && n.sc && n.sc.h)
          const along = horiz ? dx >= DRAG_SLOP && dx >= dy : dy >= DRAG_SLOP && dy >= dx
          if (along && keep('scrollDrag', e)) {
            this.dragging = true
            this.send('dragstart', this.id())
          }
        }
      }
      this.onTouch(e)
    },
    onScrollTouchEnd(e) {
      const cancelled = String(e && e.type).toLowerCase() === 'touchcancel'
      const remaining = e && e.touches ? e.touches.length : 0
      if (cancelled || remaining === 0) {
        this.touchDown = false
        this.dragOrigin = null
        if (this.dragging) {
          this.dragging = false
          this.flushPendingScroll()
          this.send('dragend', this.id())
        }
      }
      this.onTouch(e)
    },
    onRefresh() {
      this.send('refresh', this.id())
    },
    syncReadonly(n) {
      const id = n ? n.id : null
      const v = n && n.v != null ? n.v : ''
      const ro = !!(n && n.fd && n.fd.ro)
      const ml = !!(n && n.fd && n.fd.ml)
      const prev = this.roState
      this.roState = { id, v, ro, ml }
      if (prev && (prev.id !== id || prev.v !== v || prev.ro !== ro || prev.ml !== ml)) {
        this.clearReadonlyRevert()
      }
    },
    clearReadonlyRevert() {
      this.roRevertSeq = (this.roRevertSeq || 0) + 1
      if (this.data && this.data.roVal != null) {
        this.setData({ roVal: null })
      }
    },
    // Alipay's onInput has no return value and node is a prop this component
    // does not own. Read-only <input> and <textarea> stay enabled with
    // controlled="{{!!node.fd.ro}}" and bind value through component-local
    // roVal: setting roVal to the attempted value first avoids a blank flash
    // and guarantees a diff, then clearing roVal in the setData callback
    // restores node.v.
    revertReadonly(e, held) {
      const attempted = e && e.detail && typeof e.detail.value === 'string' ? e.detail.value : null
      if (attempted === null || attempted === held) {
        if (this.data && this.data.roVal != null) this.clearReadonlyRevert()
        return
      }
      const seq = (this.roRevertSeq = (this.roRevertSeq || 0) + 1)
      const id = this.id()
      this.setData({ roVal: attempted }, () => {
        if (this.isDetached || this.roRevertSeq !== seq) return
        const cur = this.props.node
        if (!cur || cur.id !== id) return
        this.setData({ roVal: null })
      })
    },
    onInput(e) {
      const node = this.props.node
      if (node && node.fd && node.fd.ro) {
        this.revertReadonly(e, node.v || '')
        return
      }
      this.send('input', this.id(), e.detail.value)
    },
    onConfirm(e) {
      const node = this.props.node
      this.send('confirm', this.id(), node && node.fd && node.fd.ro ? node.v || '' : e.detail.value)
    },
    onFocus(e) {
      this.send('focus', this.id())
      const d = e && e.detail
      if (d && d.height > 0) {
        this.keyboardHeight = d.height
        this.send('keyboard', 0, d.height, d.duration || 0.25)
      }
    },
    onBlur(e) {
      const node = this.props.node
      if (node && node.fd && node.fd.ro) this.revertReadonly(e, node.v || '')
      this.send('blur', this.id())
      if (this.keyboardHeight > 0) {
        this.keyboardHeight = 0
        this.send('keyboard', 0, 0, 0.25)
      }
    },
    onLoad(e) {
      this.send('imgload', this.id(), e.detail.width, e.detail.height)
    },
    onCanvasLoad(e) {
      const src = (e && e.currentTarget && e.currentTarget.dataset && e.currentTarget.dataset.src) || ''
      this.send('cvload', this.id(), src)
    },
    onError(e) {
      this.send('imgerror', this.id(), e.detail.errMsg || 'the image did not load')
    },
    onSelHandle(e) {
      const phase = PHASES[String(e.type).toLowerCase()]
      if (phase == null) return
      const [x, y] = point(e)
      const h = Number((e.currentTarget && e.currentTarget.dataset && e.currentTarget.dataset.h) || 0)
      this.send('selhandle', this.id(), h, phase, x || 0, y || 0)
    },
    videoCommand(vc) {
      if (!Array.isArray(vc) || vc.length < 2 || vc[0] === this.lastVideoCmd) return
      this.lastVideoCmd = vc[0]
      video.run(this.id(), this, vc[1])
    },
    onVideoMeta(e) {
      const d = e.detail || {}
      this.send('vdmeta', this.id(), d.duration || 0, d.width || 0, d.height || 0)
    },
    onVideoPlay() {
      this.send('vdplay', this.id())
    },
    onVideoPause() {
      this.send('vdpause', this.id())
    },
    onVideoEnd() {
      this.send('vdend', this.id())
    },
    onVideoTime(e) {
      const d = e.detail || {}
      this.send('vdtime', this.id(), d.currentTime || 0, d.duration || 0)
    },
    onVideoWait() {
      this.send('vdwait', this.id())
    },
    onVideoError(e) {
      const d = e.detail || {}
      this.send('vderror', this.id(), d.errMsg || 'the video could not play')
    },
    setKaStyle(style) {
      if (!style && !this.kaStyled) return
      this.kaStyled = !!style
      this.setData({ kaStyle: style })
    },
    stopKeyframes(clear) {
      this.running = null
      this.kaKey = ''
      if (this.kaTimer) {
        clearTimeout(this.kaTimer)
        this.kaTimer = null
      }
      if (clear) this.setKaStyle('')
    },
    // A keyframe animation (op ka): {d, n, delay, fill, f}, stepped across
    // its offsets as render-layer CSS transitions and started again at
    // each iteration's end. Its fill's bit 1 keeps the last frame after the
    // last iteration and bit 2 shows the first during the delay.
    keyframes(ka) {
      const key = ka ? JSON.stringify(ka) : ''
      if (key === (this.kaKey || '')) return
      this.stopKeyframes(!ka)
      if (!ka || !Array.isArray(ka.f) || ka.f.length === 0) return
      this.kaKey = key
      this.running = ka
      const frames = ka.f
      const duration = Number(ka.d) || 0
      let left = ka.n || Infinity
      const step = (i) => {
        if (this.running !== ka) return
        if (i >= frames.length) {
          if (--left > 0 && this.running === ka) {
            run()
          } else if (!(ka.fill & 1)) {
            this.setKaStyle('')
          }
          return
        }
        const prev = frames[i - 1]
        const curr = frames[i]
        const o0 = prev.offset != null ? prev.offset : (i - 1) / (frames.length - 1)
        const o1 = curr.offset != null ? curr.offset : i / (frames.length - 1)
        const segMs = Math.max(0, Math.round((o1 - o0) * duration))
        const ease = prev.ease || 'linear'
        this.setKaStyle(
          frameStyle(curr) + 'transition:opacity ' + segMs + 'ms ' + ease + ',transform ' + segMs + 'ms ' + ease + ';'
        )
        this.kaTimer = setTimeout(() => {
          this.kaTimer = null
          step(i + 1)
        }, segMs)
      }
      const run = () => {
        if (this.running !== ka) return
        this.setKaStyle(frameStyle(frames[0]) + 'transition:none;')
        if (frames.length === 1) {
          this.kaTimer = setTimeout(() => {
            this.kaTimer = null
            step(1)
          }, Math.max(0, duration))
          return
        }
        this.kaTimer = setTimeout(() => {
          this.kaTimer = null
          step(1)
        }, 16)
      }
      if (ka.delay > 0) {
        if (ka.fill & 2) this.setKaStyle(frameStyle(frames[0]) + 'transition:none;')
        this.kaTimer = setTimeout(() => {
          this.kaTimer = null
          run()
        }, ka.delay)
      } else {
        run()
      }
    },
  },
})
