(() => {
  // ---- toString() 伪装（防 Function.prototype.toString 检测） ----
  // 风控探针通过 Object.getOwnPropertyDescriptor(Navigator.prototype, 'xxx').get.toString()
  // 检查 getter 是否为原生（含 [native code]）。JS 级 patch 的箭头函数 toString()
  // 返回源码（如 "() => 8"），与 [native code] 矛盾，直接暴露篡改。这里拦截
  // Function.prototype.toString，让所有被 patch 的函数在 toString() 时返回对应的
  // [native code] 形状，与真实浏览器不可区分。
  const nativeToString = Function.prototype.toString;
  const fnToStringMap = new WeakMap();
  const registerNative = (fn, fakeStr) => {
    try {
      fnToStringMap.set(fn, fakeStr);
      // 同步伪装 name 属性：箭头函数 name 为空串，原生 getter 为
      // "get hardwareConcurrency"，构造器为 "DateTimeFormat" 等。
      const nameMatch = fakeStr.match(/^function ([\w ]+)\(\)/);
      if (nameMatch) {
        Object.defineProperty(fn, 'name', {value: nameMatch[1], configurable: true});
      }
    } catch (error) {}
  };
  const toStringInterceptor = function() {
    const fake = fnToStringMap.get(this);
    if (fake !== undefined) return fake;
    return nativeToString.call(this);
  };
  registerNative(toStringInterceptor, 'function toString() { [native code] }');
  try {
    Object.defineProperty(Function.prototype, 'toString', {
      value: toStringInterceptor, configurable: true, writable: true
    });
  } catch (error) {}

  const defineGetter = (target, name, getter) => {
    try {
      Object.defineProperty(target, name, {get: getter, configurable: true});
      registerNative(getter, 'function get ' + name + '() { [native code] }');
    } catch (error) {}
  };
  const overrideNavigatorGetter = (name, getter) => {
    // 只在 Navigator.prototype 上覆盖——真实 Chrome 的 navigator 实例无 own property，
    // 全继承自原型。在 window.navigator 上加 own descriptor 会被
    // Object.getOwnPropertyDescriptor(window.navigator, name) !== undefined 检测。
    defineGetter(Navigator.prototype, name, getter);
  };
  const languages = Object.freeze(["en-US","en"]);
  overrideNavigatorGetter('hardwareConcurrency', () => 12);
  overrideNavigatorGetter('deviceMemory', () => 8);
  overrideNavigatorGetter('language', () => "en-US");
  overrideNavigatorGetter('languages', () => Array.from(languages));
  if (true) {
    overrideNavigatorGetter('gpu', () => undefined);
  }
  // navigator.webdriver【绝不可用 JS 覆盖】——Google 登录风控实锤：真实 Chrome 的
  // webdriver 由引擎（fingerprint-chromium）以原生 getter 提供（toString 含
  // [native code]，值为 false）。一旦守卫脚本用 JS 箭头函数覆盖 Navigator.prototype
  // .webdriver，getter.toString() 变成 "() => false"，与原生形状矛盾；即使配 toString
  // 拦截器伪装，风控也能用干净 realm 对比 descriptor 引用识破——覆盖即被拦
  // ("Couldn't sign you in / may not be secure")。引擎原生值本就是 false 且原生形状，
  // 无需也不许再钉。删除 overrideNavigatorGetter('webdriver', ...)（c15ec373 引入）。

  // ---- 屏幕几何伪装（screen.* 与 window.outer*） ----
  // 深审发现：守卫脚本此前完全没 patch screen.*，且 Screen* 与 Viewport* 同源同值
  // （screen == viewport）。真实桌面浏览器 screen.height > window.innerHeight（有
  // 标签栏/书签栏/系统 Dock/任务栏），screen 完全等于 viewport 是无 chrome UI 的
  // 典型无头/自动化特征。这里把 screen.width/height/availWidth/availHeight/
  // colorDepth/pixelDepth 与 window.outerWidth/outerHeight 钉成自洽派生值，满足
  // screen ≥ avail ≥ outer > viewport(inner)。window.innerWidth/innerHeight 不动，
  // 由布局依据 --window-size(=outer) 自然得出。所有 patch try/catch，绝不阻断页面。
  try {
    const overrideScreenGetter = (name, getter) => {
      // 只在 Screen.prototype 上覆盖——真实 Chrome 的 window.screen 实例无 own
      // property，全继承自原型。在实例上加 own descriptor 会被检测。
      if (typeof Screen !== 'undefined' && Screen.prototype) {
        defineGetter(Screen.prototype, name, getter);
      }
    };
    overrideScreenGetter('width', () => 1920);
    overrideScreenGetter('height', () => 1080);
    overrideScreenGetter('availWidth', () => 1920);
    overrideScreenGetter('availHeight', () => 1033);
    overrideScreenGetter('colorDepth', () => 24);
    overrideScreenGetter('pixelDepth', () => 24);
    defineGetter(window, 'outerWidth', () => 1321);
    defineGetter(window, 'outerHeight', () => 880);
  } catch (error) {}

  // ---- plugins / mimeTypes / window.chrome：不覆盖，引擎原生值透传 ----
  // 【血泪教训 · Google 登录风控实锤】fingerprint-chromium 引擎原生就提供了形状完全
  // 正确的 navigator.plugins/mimeTypes/window.chrome（与真实桌面 Chrome 一致：5 个
  // PDF Viewer Plugin、application/pdf+text/pdf、window.chrome={app,csi,loadTimes}，
  // 且方法全在各自原型上不可枚举、Object.getPrototypeOf(navigator.plugins)===
  // PluginArray.prototype 直接一层）。任何 JS 级伪造——无论 defineProperty 多精细——
  // 都会在「原型链层数 / getOwnPropertyDescriptor / Object.keys」任一探针下露馅：
  //   ① 字面量伪造 → length/item/namedItem/refresh 变成 own+可枚举+数据属性（真实是原型方法）；
  //   ② 中间原型伪造 → 原型链多一层，getPrototypeOf !== PluginArray.prototype；
  //   ③ 包装 permissions.query → own:true（真实 own:false）；
  //   ④ 补 window.chrome.runtime → 真实桌面 Chrome 根本无此对象。
  // 以上每一条都被 Google 登录页实测触发 "Couldn't sign you in / may not be secure"。
  // 结论：这里【完全不 patch】，让引擎原生真实值透传——真的永远比伪造的更安全。
  // （0.3.17 时代守卫脚本也只 patch 引擎给不了的值，从不碰 plugins/chrome。）
  const intlLocale = "en-US";
  // 判定「未显式指定 locale」：locales 为 undefined、空数组 []、空字符串 ""、或
  // null 时一律视为未指定，钉到 intlLocale。此前只判 undefined——new Intl.*([])
  // 传空数组不等于 undefined，会回落到宿主默认 locale（Windows 上会漏）。空数组/
  // 空字符串在语义上等同于「调用方没选 locale」，因此同样钉到沙箱 locale。
  const isUnspecifiedLocale = (locales) => {
    return locales === undefined || locales === null || locales === '' ||
      (Array.isArray(locales) && locales.length === 0);
  };
  const pinIntlConstructor = (name) => {
    try {
      const Original = Intl[name];
      if (typeof Original !== 'function') return;
      const patched = function (locales, options) {
        if (isUnspecifiedLocale(locales)) {
          locales = intlLocale;
        }
        if (new.target) {
          try {
            return Reflect.construct(Original, [locales, options], new.target);
          } catch (error) {
            return new Original(locales, options);
          }
        }
        return Original(locales, options);
      };
      patched.prototype = Original.prototype;
      try { Object.defineProperty(patched, 'name', {value: Original.name, configurable: true}); } catch (error) {}
      try { Object.defineProperty(patched, 'length', {value: Original.length, configurable: true}); } catch (error) {}
      if (typeof Original.supportedLocalesOf === 'function') {
        try { Object.defineProperty(patched, 'supportedLocalesOf', {value: Original.supportedLocalesOf.bind(Original), configurable: true, enumerable: false}); } catch (error) {}
      }
      registerNative(patched, 'function ' + Original.name + '() { [native code] }');
      Intl[name] = patched;
    } catch (error) {}
  };
  // Intl.DisplayNames 不可钉：其 locale 首参在规范上是必填的（new Intl.DisplayNames
  // (locales, options) 缺 locales 会抛 TypeError），真实桌面代码几乎总是显式传 locale，
  // 钉死反而改变其行为/抛错形状。故只钉「首参可选」的构造器（下方列表），DisplayNames
  // 刻意不钉，仅在 undefined 时也无能为力——保持原生抛错以维持行为一致。
  ['DateTimeFormat', 'NumberFormat', 'Collator', 'PluralRules', 'RelativeTimeFormat', 'ListFormat', 'Segmenter'].forEach(pinIntlConstructor);

  // ---- Date.prototype.toLocale* 钉到 intlLocale ----
  // date.toLocaleString()/toLocaleDateString()/toLocaleTimeString() 不传 locales 时走
  // 宿主默认 locale（内部等价于 new Intl.DateTimeFormat(undefined, ...)），此前未覆盖，
  // Windows 上会漏宿主真实 locale。这里包装这三个方法：当调用方未显式传 locales
  // （undefined/null/空串/空数组）时改传 intlLocale，显式传了则尊重原值。其余
  // toLocale* 变体（如 toLocaleString 的 Number 版）由 Intl 构造器钉死间接覆盖。
  const pinDateToLocale = (method) => {
    try {
      const original = Date.prototype[method];
      if (typeof original !== 'function') return;
      const patched = function (locales, options) {
        const effective = isUnspecifiedLocale(locales) ? intlLocale : locales;
        return original.call(this, effective, options);
      };
      try { Object.defineProperty(patched, 'name', {value: original.name, configurable: true}); } catch (error) {}
      try { Object.defineProperty(patched, 'length', {value: original.length, configurable: true}); } catch (error) {}
      registerNative(patched, 'function ' + original.name + '() { [native code] }');
      Date.prototype[method] = patched;
    } catch (error) {}
  };
  ['toLocaleString', 'toLocaleDateString', 'toLocaleTimeString'].forEach(pinDateToLocale);

  // ---- 计时器侧信道降噪（默认关闭，开关控制） ----
  // 评估结论（见本批 SUMMARY）：performance.now()/Date.now() 的高分辨率可被用于
  // 计时侧信道（缓存/频谱/ Spectre 类探测、以及「测调度抖动判断是否 VM」的虚拟化
  // 检测）。对策是对返回值做微秒级取整（round 到 100us 粒度）降噪。但本批【默认不启用】：
  //  ① 沙箱内跑 VM/远程浏览器时，调度抖动主要来自虚拟化与代理链路，远大于 JS 计时
  //     分辨率，取整对「是否 VM」的判定几乎无增益——攻击者用网络 RTT/渲染帧率即可
  //     更稳地判 VM，无需依赖 performance.now 的微秒噪声；
  //  ② 取整会破坏依赖高精度计时的合法站点（性能测量、动画帧预算、Web Audio 调度、
  //     基准测试），引入可见功能回退；
  //  ③ Chromium 已自带 --disable-features 级的高分辨率计时降噪与 site-isolation
  //     约束，工程收益边际。
  // 因此仅保留一个开关控制的实现（TIMER_NOISE_REDUCTION_ENABLED 默认 false），需要时
  // 翻为 true 即可启用，不必改代码。粒度 100us：与 Tor Browser 的 privacy.resistFingerprinting
  // 取整量级一致，兼顾降噪与可用性。
  const TIMER_NOISE_REDUCTION_ENABLED = false;
  if (TIMER_NOISE_REDUCTION_ENABLED) {
    try {
      const TIMER_GRAIN_US = 100; // 100 微秒粒度
      const roundTimer = (value) => Math.round(value * 1000 / TIMER_GRAIN_US) * TIMER_GRAIN_US / 1000;
      // performance.now()（毫秒、含亚毫秒小数）→ 取整。
      if (self.performance && typeof self.performance.now === 'function') {
        const originalPerfNow = self.performance.now.bind(self.performance);
        self.performance.now = () => roundTimer(originalPerfNow());
      }
      // Date.now()（整数毫秒）本身已是毫秒粒度，取整到 100us 无意义；若要降噪需引入
      // 毫秒级抖动（如 1~2ms 随机偏移），但 Date.now 是站点显式取墙钟时间的常用 API，
      // 抖动会破坏大量依赖时间戳的合法逻辑。故 Date.now 默认不动，仅注释标注此决策。
    } catch (error) {}
  }

  // ---- Worker/SharedWorker 伪装（跨执行上下文一致性） ----
  // 深审发现：content script 只作用于主线程，Worker/SharedWorker 里的
  // navigator.hardwareConcurrency/deviceMemory/language/languages/Intl 读到的
  // 全是宿主真实值，与主线程伪装值矛盾，被风控「读 worker 值比对主线程」抓包。
  // deviceMemory 没有引擎 flag，只能靠脚本补齐。这里的 workerBootstrapSource 是
  // 一段可注入 Worker 全局作用域（self）的精简伪装源码，与主线程同一份值。
  //
  // 已知限制（残留风险）：
  //  - ServiceWorker.register 难以干净 hook（注册时机在页面加载、脚本经网络层
  //    校验、且 SW 生命周期独立），本批不补丁，仅标注为已知残留风险。
  //  - module worker（opts.type === 'module'）与 importScripts 的嵌套场景
  //    只尽力而为：bootstrap 为经典脚本语法，注入 module worker 顶部仍有效，
  //    但 worker 内部再 importScripts 的脚本不会再被本 hook 覆盖。
  const workerBootstrapSource = "(() =\u003e {\n  const nav = self.navigator;\n  if (!nav) return;\n  // ---- toString() 伪装（与主线程一致，防 Worker 内 Function.prototype.toString 检测） ----\n  const nativeToString = Function.prototype.toString;\n  const fnToStringMap = new WeakMap();\n  const registerNative = (fn, fakeStr) =\u003e {\n    try {\n      fnToStringMap.set(fn, fakeStr);\n      // 同步伪装 name 属性：箭头函数 name 为空串，原生 getter 为\n      // \"get hardwareConcurrency\"，构造器为 \"DateTimeFormat\" 等。\n      const nameMatch = fakeStr.match(/^function ([\\w ]+)\\(\\)/);\n      if (nameMatch) {\n        Object.defineProperty(fn, 'name', {value: nameMatch[1], configurable: true});\n      }\n    } catch (error) {}\n  };\n  const toStringInterceptor = function() {\n    const fake = fnToStringMap.get(this);\n    if (fake !== undefined) return fake;\n    return nativeToString.call(this);\n  };\n  registerNative(toStringInterceptor, 'function toString() { [native code] }');\n  try {\n    Object.defineProperty(Function.prototype, 'toString', {\n      value: toStringInterceptor, configurable: true, writable: true\n    });\n  } catch (error) {}\n\n  const defineGetter = (target, name, getter) =\u003e {\n    try {\n      Object.defineProperty(target, name, {get: getter, configurable: true});\n      registerNative(getter, 'function get ' + name + '() { [native code] }');\n    } catch (error) {}\n  };\n  // 只在 WorkerNavigator.prototype 上覆盖——真实 Worker 的 navigator 实例无 own\n  // property，全继承自原型（与主线程 Navigator.prototype 同理）。\n  const navProto = Object.getPrototypeOf(nav) || nav;\n  const languages = Object.freeze([\"en-US\",\"en\"]);\n  defineGetter(navProto, 'hardwareConcurrency', () =\u003e 12);\n  defineGetter(navProto, 'deviceMemory', () =\u003e 8);\n  defineGetter(navProto, 'language', () =\u003e \"en-US\");\n  defineGetter(navProto, 'languages', () =\u003e Array.from(languages));\n  // Worker 内 webdriver 同样【绝不可用 JS 覆盖】：真实 Worker 的 webdriver 由引擎原生\n  // 提供（false、[native code]），JS 覆盖会让 getter.toString() 露馅，被「读 worker\n  // webdriver 比对主线程」的风控探针抓包（与主线程同因，Google 登录实测）。引擎原生\n  // 值已正确，删除 defineGetter(navProto, 'webdriver', ...)。\n  if (true) {\n    defineGetter(navProto, 'gpu', () =\u003e undefined);\n  }\n  const intlLocale = \"en-US\";\n  // 与主线程一致：locales 为 undefined/null/空串/空数组时一律钉到 intlLocale\n  // （空数组不等于 undefined，此前只判 undefined 会让 new Intl.*([]) 回落宿主默认）。\n  const isUnspecifiedLocale = (locales) =\u003e {\n    return locales === undefined || locales === null || locales === '' ||\n      (Array.isArray(locales) \u0026\u0026 locales.length === 0);\n  };\n  const pinIntlConstructor = (name) =\u003e {\n    try {\n      const Original = Intl[name];\n      if (typeof Original !== 'function') return;\n      const patched = function (locales, options) {\n        if (isUnspecifiedLocale(locales)) {\n          locales = intlLocale;\n        }\n        if (new.target) {\n          try {\n            return Reflect.construct(Original, [locales, options], new.target);\n          } catch (error) {\n            return new Original(locales, options);\n          }\n        }\n        return Original(locales, options);\n      };\n      patched.prototype = Original.prototype;\n      try { Object.defineProperty(patched, 'name', {value: Original.name, configurable: true}); } catch (error) {}\n      try { Object.defineProperty(patched, 'length', {value: Original.length, configurable: true}); } catch (error) {}\n      registerNative(patched, 'function ' + Original.name + '() { [native code] }');\n      Intl[name] = patched;\n    } catch (error) {}\n  };\n  // DisplayNames 首参必填，刻意不钉（见主线程说明）。\n  ['DateTimeFormat', 'NumberFormat', 'Collator', 'PluralRules', 'RelativeTimeFormat', 'ListFormat', 'Segmenter'].forEach(pinIntlConstructor);\n  // Date.prototype.toLocale* 未显式传 locales 时钉到 intlLocale（与主线程一致，\n  // 堵住 Worker 内走宿主默认 locale 的泄漏）。\n  const pinDateToLocale = (method) =\u003e {\n    try {\n      const original = Date.prototype[method];\n      if (typeof original !== 'function') return;\n      const patched = function (locales, options) {\n        const effective = isUnspecifiedLocale(locales) ? intlLocale : locales;\n        return original.call(this, effective, options);\n      };\n      try { Object.defineProperty(patched, 'name', {value: original.name, configurable: true}); } catch (error) {}\n      try { Object.defineProperty(patched, 'length', {value: original.length, configurable: true}); } catch (error) {}\n      registerNative(patched, 'function ' + original.name + '() { [native code] }');\n      Date.prototype[method] = patched;\n    } catch (error) {}\n  };\n  ['toLocaleString', 'toLocaleDateString', 'toLocaleTimeString'].forEach(pinDateToLocale);\n})();";
  const patchWorkerConstructor = (ctorName) => {
    try {
      const Original = self[ctorName];
      if (typeof Original !== 'function') return;
      const wrapped = function (scriptURL, options) {
        // 尽力而为：先 fetch 取回脚本源码，把 bootstrap prepend 进去，再用 Blob
        // 生成新 URL 传给原生构造器。跨域 worker 脚本 fetch 会被 CORS 挡，此时
        // catch 住并回退用原构造器，保证页面正常 Worker 不被破坏。
        try {
          const url = String(scriptURL);
          const request = new XMLHttpRequest();
          request.open('GET', url, false); // 同步取回，保证构造返回前拿到源码
          request.send(null);
          if (request.status >= 200 && request.status < 300 && typeof request.responseText === 'string') {
            const source = workerBootstrapSource + '\n;\n' + request.responseText;
            const blob = new Blob([source], {type: 'application/javascript'});
            const blobURL = URL.createObjectURL(blob);
            return new Original(blobURL, options);
          }
        } catch (error) {}
        return new Original(scriptURL, options);
      };
      try { wrapped.prototype = Original.prototype; } catch (error) {}
      try { Object.defineProperty(wrapped, 'name', {value: Original.name, configurable: true}); } catch (error) {}
      try { Object.defineProperty(wrapped, 'length', {value: Original.length, configurable: true}); } catch (error) {}
      registerNative(wrapped, 'function ' + Original.name + '() { [native code] }');
      self[ctorName] = wrapped;
    } catch (error) {}
  };
  try {
    patchWorkerConstructor('Worker');
    patchWorkerConstructor('SharedWorker');
  } catch (error) {}
})();