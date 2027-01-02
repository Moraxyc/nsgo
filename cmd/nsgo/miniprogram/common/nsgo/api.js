// The mini program's APIs as Go calls them: WeChat's names, options and
// results, whichever platform runs the app. WeChat, QQ and Douyin share
// them, give or take a few; Alipay's are translated one by one. What a
// platform lacks is left undefined, and Go answers the request as failed.

'use strict'

/** The platform's global object of APIs, by config.js's platform. */
function globalOf(platform) {
  /* global wx, qq, tt, my */
  switch (platform) {
    case 'qq':
      return typeof qq !== 'undefined' ? qq : undefined
    case 'douyin':
      return typeof tt !== 'undefined' ? tt : undefined
    case 'alipay':
      return typeof my !== 'undefined' ? my : undefined
  }
  return typeof wx !== 'undefined' ? wx : undefined
}

/** The APIs of platform, read from base, its global object. */
function apiOf(platform, base) {
  if (!base) throw new Error('nsgo: no ' + platform + ' APIs in this mini program')
  if (platform === 'wechat') return base
  const api = Object.create(base)
  // Older QQ and Douyin versions pick images alone.
  if (typeof base.chooseMedia !== 'function' && typeof base.chooseImage === 'function') {
    api.chooseMedia = (o) =>
      base.chooseImage({
        count: o.count,
        sourceType: o.sourceType,
        sizeType: o.sizeType,
        success: (r) => o.success({ tempFiles: imageFiles(r) }),
        fail: o.fail,
      })
  }
  if (platform === 'alipay') alipay(api, base)
  return api
}

/** The files chooseImage picked, as chooseMedia's tempFiles. */
function imageFiles(r) {
  if (r.tempFiles) return r.tempFiles.map((f) => ({ tempFilePath: f.tempFilePath || f.path }))
  return (r.tempFilePaths || r.apFilePaths || []).map((p) => ({ tempFilePath: p }))
}

const ALIPAY_SCOPES = {
  'scope.record': 'audioRecord',
  'scope.camera': 'camera',
  'scope.bluetooth': 'bluetooth',
}

/** Alipay's authSetting keys translated to WeChat's scope names. */
function alipayAuthSetting(raw) {
  const out = Object.assign({}, raw)
  for (const scope of Object.keys(ALIPAY_SCOPES)) {
    const key = ALIPAY_SCOPES[scope]
    if (typeof raw[key] === 'boolean') out[scope] = raw[key]
  }
  return out
}

function alipaySettingResult(r) {
  if (!r || !r.authSetting || typeof r.authSetting !== 'object') return {}
  return { authSetting: alipayAuthSetting(r.authSetting) }
}

/** Alipay's APIs under WeChat's names. */
function alipay(api, my) {
  const call = (name, o) => (typeof my[name] === 'function' ? my[name](o) : o.fail && o.fail({ errMsg: name + ' is missing' }))
  api.setClipboardData = (o) =>
    call('setClipboard', {
      text: o.data,
      success: o.success,
      fail: (e) => o.fail && o.fail({ errMsg: String((e && (e.errorMessage || e.errMsg)) || 'setClipboard failed') }),
    })
  api.getClipboardData = (o) =>
    call('getClipboard', { success: (r) => o.success({ data: r.text }), fail: o.fail })
  api.setNavigationBarTitle = (o) => call('setNavigationBar', { title: o.title, success: o.success, fail: o.fail })
  api.setNavigationBarColor = (o) =>
    call('setNavigationBar', { backgroundColor: o.backgroundColor, success: o.success, fail: o.fail })
  api.hideKeyboard = (o) => {
    if (typeof my.hideKeyboard === 'function') my.hideKeyboard()
    if (o && o.success) o.success({})
  }
  api.showActionSheet = (o) =>
    call('showActionSheet', {
      title: o.alertText,
      items: o.itemList,
      success: (r) => (r.index >= 0 ? o.success({ tapIndex: r.index }) : o.fail({ errMsg: 'cancel' })),
      fail: o.fail,
    })
  api.showModal = (o) => {
    if (o.editable && typeof my.prompt === 'function') {
      return call('prompt', {
        title: o.title,
        message: o.message || '',
        placeholder: o.placeholderText || '',
        okButtonText: o.confirmText,
        cancelButtonText: o.cancelText,
        success: (r) =>
          o.success({
            confirm: !!r.ok,
            cancel: !r.ok,
            content: typeof r.inputValue === 'string' ? r.inputValue : undefined,
          }),
        fail: o.fail,
      })
    }
    if (!o.showCancel) {
      return call('alert', {
        title: o.title,
        content: o.content,
        buttonText: o.confirmText,
        success: () => o.success({ confirm: true }),
        fail: o.fail,
      })
    }
    call('confirm', {
      title: o.title,
      content: o.content,
      confirmButtonText: o.confirmText,
      cancelButtonText: o.cancelText,
      success: (r) => o.success({ confirm: !!r.confirm }),
      fail: o.fail,
    })
  }
  api.chooseMedia = (o) =>
    call('chooseImage', {
      count: o.count,
      sourceType: o.sourceType,
      sizeType: o.sizeType,
      success: (r) => o.success({ tempFiles: imageFiles(r) }),
      fail: o.fail,
    })
  // Alipay picks no files from chats.
  api.chooseMessageFile = undefined
  api.openDocument = (o) =>
    call('openDocument', {
      filePath: o.filePath,
      fileType: String(o.filePath).split('.').pop(),
      success: o.success,
      fail: o.fail,
    })
  api.getStorageSync = (key) => {
    const r = my.getStorageSync({ key })
    return r ? r.data : undefined
  }
  api.setStorageSync = (key, data) => my.setStorageSync({ key, data })
  api.removeStorageSync = (key) => my.removeStorageSync({ key })
  api.loadFontFace = (o) =>
    call('loadFontFace', {
      family: o.family,
      source: o.source,
      desc: o.desc,
      success: o.success,
      fail: o.fail,
    })
  api.createVideoContext = (id) => (typeof my.createVideoContext === 'function' ? my.createVideoContext(id) : null)
  api.getFileSystemManager = () => {
    const fs = my.getFileSystemManager()
    return {
      readFileSync(filePath, encoding) {
        const r = fs.readFileSync(encoding ? { filePath, encoding } : { filePath })
        return r && r.data !== undefined ? r.data : r
      },
      writeFileSync(filePath, data) {
        return fs.writeFileSync({ filePath, data })
      },
      unlinkSync(filePath) {
        if (typeof fs.unlinkSync === 'function') return fs.unlinkSync({ filePath })
        if (typeof fs.unlink === 'function') fs.unlink({ filePath })
      },
      unlink(o) {
        if (typeof fs.unlink === 'function') fs.unlink({ filePath: o.filePath, success: o.success, fail: o.fail })
      },
      readFile(o) {
        const opts = {
          filePath: o.filePath,
          success: (r) => o.success && o.success({ data: r && r.data }),
          fail: (e) => o.fail && o.fail({ errMsg: String((e && (e.errorMessage || e.errMsg)) || 'readFile failed') }),
        }
        if (o.encoding) opts.encoding = o.encoding
        fs.readFile(opts)
      },
    }
  }
  api.request = (o) => {
    if (typeof my.request !== 'function') {
      if (o && o.fail) o.fail({ errMsg: 'request is missing' })
      return undefined
    }
    return my.request({
      url: o.url,
      method: o.method,
      headers: o.header,
      data: o.data,
      dataType: o.responseType === 'arraybuffer' ? 'arraybuffer' : 'text',
      enableChunked: !!o.enableChunked,
      success: (r) =>
        o.success &&
        o.success({
          statusCode: r && (r.statusCode != null ? r.statusCode : r.status),
          header: (r && (r.header || r.headers)) || {},
          data: r && r.data,
        }),
      fail: o.fail,
    })
  }
  api.getSetting =
    typeof my.getSetting === 'function'
      ? (o) =>
          my.getSetting({
            success: (r) => o && o.success && o.success(alipaySettingResult(r)),
            fail: o && o.fail,
          })
      : undefined
  api.openSetting =
    typeof my.openSetting === 'function'
      ? (o) =>
          my.openSetting({
            success: (r) => o && o.success && o.success(alipaySettingResult(r)),
            fail: o && o.fail,
          })
      : undefined
  // Alipay prompts for hardware permissions on demand rather than exposing a
  // proactive authorize API; forward only when the host provides one.
  api.authorize =
    typeof my.authorize === 'function'
      ? (o) =>
          my.authorize({
            scope: (o && ALIPAY_SCOPES[o.scope]) || (o && o.scope),
            success: o && o.success,
            fail: o && o.fail,
          })
      : undefined
}

module.exports = { globalOf, apiOf }
