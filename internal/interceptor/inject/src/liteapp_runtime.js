/**
 * @file LiteApp 运行时
 *
 * 微信 4.x 开启视频号 LiteApp 灰度时，页面由本地包渲染、主文档不经过
 * 系统代理，常规 MITM 注入失效。但页面外壳仍会从 res.wx.qq.com 加载
 * libpag SDK，代理在该响应尾部追加本运行时后，即可进入 LiteApp 页面
 * 上下文：捕获页面自身的 webpack require 与 API 模块，包装并主动调用
 * 页面 API 获取视频详情（含解密 key），再通过 /__assets 端点拉取
 * web 版注入栈（bootstrap）在页面内复活，识别事件照常上报。
 *
 * 与上游 wx_channels_download 的 runtime.js 对齐，并包含 PR #640 的
 * 微信 4.2.x 导出形状适配（API 模块导出实例而非类）。
 */
(function () {
  if (
    typeof window === "undefined" ||
    typeof document === "undefined" ||
    location.origin !== "https://liteapp.weixin.qq.com" ||
    !location.pathname.startsWith(
      "/a/finder/wxalite28e098851253e34f4777f7ca024236fd/",
    ) ||
    window.__wxchannels_liteapp_rewrite__
  ) {
    return;
  }

  const base = "https://res.wx.qq.com/__assets/wxchannels/liteapp/";
  const model = {
    stage: "waiting",
    revision: "direct-wrap-v2-navigation-4.2.x",
    methods: 0,
    init_events: 0,
    detail_events: 0,
    app: null,
    require: null,
    wrapped: new WeakSet(),
    navigation_unsubscribe: null,
    error: "",
    async report(stage) {
      this.stage = stage;
      const root = document.querySelector("#app");
      try {
        await fetch(base + "status", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            stage,
            revision: this.revision,
            methods: this.methods,
            init_events: this.init_events,
            detail_events: this.detail_events,
            app_preserved: !!this.app && root?.__vue_app__ === this.app,
            error: this.error,
          }),
        });
      } catch (error) {
        console.warn("[wxchannels LiteApp status]", error);
      }
    },
    capture() {
      const chunks = window.webpackChunk;
      if (!chunks || !document.querySelector("#app")?.__vue_app__) {
        return false;
      }
      chunks.push([
        ["wxchannels_mitm_" + Date.now()],
        {},
        (require) => {
          this.require = require;
        },
      ]);
      return !!this.require?.m;
    },
    // API 模块的导出既可能是类本身（旧构建）也可能是已构造的实例
    // （4.2.x 在同一个模块里混用两种形态）。统一解析出 prototype，
    // 让 patching 与实例化共用一条路径。来自上游 PR #640。
    api_targets(exports) {
      const targets = new Map();
      for (const value of Object.values(exports)) {
        if (value === null || value === undefined) {
          continue;
        }
        const prototype =
          typeof value === "function"
            ? value.prototype
            : Object.getPrototypeOf(value);
        if (
          !prototype ||
          typeof prototype.finderGetCommentDetail !== "function"
        ) {
          continue;
        }
        if (!targets.has(prototype)) {
          targets.set(prototype, value);
        }
      }
      return targets;
    },
    find_api_module() {
      for (const [id, factory] of Object.entries(this.require.m)) {
        const source = factory.toString();
        // 4.2.x 把 API 声明为匿名类表达式，不能再按 "new class" 排除。
        if (
          !source.includes("async finderGetCommentDetail(") ||
          !source.includes("async finderInit(")
        ) {
          continue;
        }
        const exports = this.require(id);
        if (this.api_targets(exports).size > 0) {
          return { id, exports };
        }
      }
      throw new Error("no supported LiteApp API class module found");
    },
    // 4.2.x 把详情服务移出了 services() 聚合：APILoaded 事件载荷里不再
    // 携带 finderGetCommentDetail。从 API 模块构造一个 detail 实例合并
    // 进事件载荷。来自上游 PR #640。
    detail_service(exports) {
      for (const [prototype, value] of this.api_targets(exports)) {
        if (typeof value !== "function") {
          return value;
        }
        try {
          return new value();
        } catch {
          return Object.create(prototype);
        }
      }
      throw new Error("LiteApp detail service export unavailable");
    },
    install(exports) {
      // 保留原函数与闭包，只观察成功结果并转发事件。
      const handle_data = (result) => result.data;
      const handle_object = (result) => result.data.object;
      // 事件名与本仓库 eventbus.js 的 ChannelsEvents 保持一致（无前缀）。
      const events = {
        finderInit: ["Init", handle_data],
        finderGetCommentDetail: ["OnFeedProfileLoaded", handle_object],
        finderGetCommentList: ["FeedCommentListLoaded", handle_data],
        finderPcFlow: ["PCFlowLoaded", handle_object],
        finderGetRecommend: ["RecommendFeedsLoaded", handle_object],
        getRecommendTabsFromService: [
          "RecommendFeedsLoaded",
          (result) => {
            const response = result.resp || result;
            return response.data ? response.data.object : [];
          },
        ],
        finderGetInteractionedFeedList: [
          "InteractionedFeedsLoaded",
          handle_object,
        ],
        finderGetFeedH5Url: ["GetFeedH5Url", handle_object],
        finderUserPage: ["UserFeedsLoaded", handle_object],
        finderLiveUserPage: ["LiveUserFeedsLoaded", handle_object],
        finderGetLiveInfo: ["OnLiveProfileLoaded", handle_data],
        joinLive: ["JoinLive", handle_data],
      };
      const changes = [];
      const installed = new Set();
      for (const target of this.api_targets(exports).keys()) {
        for (const [name, [event, extract]] of Object.entries(events)) {
          const previous = Object.getOwnPropertyDescriptor(target, name);
          if (!previous) {
            continue;
          }
          if (
            !previous.configurable ||
            typeof previous.value !== "function"
          ) {
            throw new Error("API method cannot be replaced: " + name);
          }
          installed.add(name);
          if (this.wrapped.has(previous.value)) {
            continue;
          }
          const original = previous.value;
          const descriptor = {
            ...previous,
            async value(...args) {
              const result = await Reflect.apply(original, this, args);
              const payload = extract(result);
              // 部分响应（如重放参数不匹配）没有 data.object，emit
              // undefined 会让下游 format_feed 崩溃，直接跳过。
              if (payload !== undefined && payload !== null) {
                WXU.emit(event, payload);
              }
              return result;
            },
          };
          changes.push({ target, name, descriptor, previous });
        }
      }
      if (
        !installed.has("finderGetCommentDetail") ||
        !installed.has("finderInit")
      ) {
        throw new Error("required API wrappers missing");
      }
      const applied = [];
      try {
        for (const change of changes) {
          Object.defineProperty(change.target, change.name, change.descriptor);
          applied.push(change);
        }
      } catch (error) {
        for (const change of applied.reverse()) {
          Object.defineProperty(change.target, change.name, change.previous);
        }
        throw error;
      }
      for (const change of changes) {
        this.wrapped.add(change.descriptor.value);
      }
      this.methods += changes.length;
    },
    install_navigation() {
      const store = this.app.config.globalProperties.$pinia?._s?.get("home");
      if (!store?.$onAction || this.navigation_unsubscribe) {
        return;
      }
      const events = {
        goToPrevFlowFeed: "GotoPrevFeed",
        goToNextFlowFeed: "GotoNextFeed",
        loadLocalPlaylist: "HomeFeedChanged",
      };
      // Pinia 订阅也会观察到组件 setup 已捕获的 action。
      this.navigation_unsubscribe = store.$onAction(({ name, after }) => {
        const event = events[name];
        if (!event) {
          return;
        }
        const previous_id = store.flowCurrentFeed?.id;
        after(() => {
          const feed = store.flowCurrentFeed;
          if (!feed?.id || feed.id === "0" || feed.id === previous_id) {
            return;
          }
          WXU.emit(event, feed);
        });
      }, true);
    },
    services() {
      const match = Object.entries(this.require.m).find(([, factory]) => {
        const source = factory.toString();
        return (
          source.includes("async finderPcFlow(") &&
          source.includes("getRecommendTabsFromService(")
        );
      });
      if (!match) {
        throw new Error("LiteApp API service exports unavailable");
      }
      return this.require(match[0]);
    },
    // 页面首次加载可能早于 runtime 安装完成，用页面自己的 API 重放
    // 当前视频详情，触发识别上报。API 重放的响应形状受参数影响可能
    // 缺少 data.object；失败后兜底直接用页面 store 中正在播放的 feed
    // 对象触发采集——它与滑动切换捕获同源同形状，最为可靠。
    async replay(api_services) {
      const api = api_services.detail;
      const properties = this.app.config.globalProperties;
      const route =
        properties.$route || properties.$router?.currentRoute?.value;
      const query =
        route?.query || Object.fromEntries(new URLSearchParams(location.search));
      try {
        if (api && typeof api?.finderGetCommentDetail === "function") {
          await api.finderInit();
          if (query.oid && query.nid) {
            await api.finderGetCommentDetail({
              needObject: 1,
              lastBuffer: "",
              scene: 146,
              direction: 2,
              identityScene: 2,
              pullScene: 6,
              objectid: query.oid,
              objectNonceId: query.nid,
              encrypted_objectid: "",
            });
          } else {
            const feed = properties.$pinia?._s?.get("feed")?.feed;
            if (feed?.id && feed.objectNonceId) {
              await api.finderGetCommentDetail({
                needObject: 1,
                lastBuffer: "",
                scene: 146,
                direction: 2,
                identityScene: 2,
                pullScene: 6,
                objectid: feed.id,
                objectNonceId: feed.objectNonceId,
                encrypted_objectid: "",
              });
            }
          }
        }
      } catch (error) {
        // API 重放失败不阻断兜底路径。
        console.warn("[wxchannels LiteApp replay]", error);
      }
      // 兜底：直接用页面当前正在播放的 feed 触发一次采集。
      // 直接打开视频号时首个视频已经在 flowCurrentFeed 里，与滑动
      // 切换捕获走完全相同的链路；重复上报由服务端按 object_id 去重。
      const stores = properties.$pinia?._s;
      const current =
        stores?.get("home")?.flowCurrentFeed || stores?.get("feed")?.feed;
      if (current?.id && current.id !== "0") {
        try {
          WXU.emit("HomeFeedChanged", current);
        } catch (error) {
          console.warn("[wxchannels LiteApp replay fallback]", error);
        }
      }
    },
    async start() {
      try {
        for (let attempt = 0; !this.capture(); attempt++) {
          if (attempt >= 300) {
            throw new Error("LiteApp Webpack or Vue runtime unavailable");
          }
          await new Promise((resolve) => setTimeout(resolve, 100));
        }
        this.app = document.querySelector("#app").__vue_app__;
        await this.report("loading");
        const api_module = this.find_api_module();
        const response = await fetch(base + "bootstrap");
        const result = await response.json();
        if (!response.ok) {
          throw new Error(result.error || "LiteApp bootstrap failed");
        }
        if (typeof window.__wx_username === "undefined") {
          window.__wx_username = "";
        }
        await view.load_bootstrap(result.bootstrap);
        if (typeof WXU === "undefined") {
          throw new Error("project injection assets did not initialize");
        }
        if (document.readyState !== "loading") {
          WXE.emit(WXE.Events.DOMContentLoaded, { href: location.href });
        }
        // 本仓库事件总线只提供特化订阅方法。
        WXU.onInit(() => {
          this.init_events++;
          void this.report("business_event");
        });
        WXU.onFetchFeedProfile(() => {
          this.detail_events++;
          void this.report("business_event");
        });
        this.install(api_module.exports);
        this.install_navigation();
        const services = this.services();
        const detail = this.detail_service(api_module.exports);
        const api_services = Object.assign({}, services, { detail });
        WXU.emit("APILoaded", api_services);
        await this.report("installed");
        await this.replay(api_services);
        await this.report("ready");
      } catch (error) {
        this.error = String(error?.message || error).slice(0, 300);
        console.warn("[wxchannels LiteApp rewrite]", error);
        await this.report("failed");
      }
    },
  };
  const view = {
    load_script(url, name) {
      const parsed = new URL(url, "https://res.wx.qq.com");
      if (
        parsed.origin !== "https://res.wx.qq.com" ||
        !parsed.pathname.startsWith("/__assets/")
      ) {
        return Promise.reject(new Error("unexpected injection asset URL"));
      }
      return new Promise((resolve, reject) => {
        const script = document.createElement("script");
        script.setAttribute("data-n", name);
        script.src = parsed.href;
        script.onload = resolve;
        script.onerror = function () {
          return reject(
            new Error("failed to load injection asset: " + parsed.pathname),
          );
        };
        document.head.appendChild(script);
      });
    },
    async load_bootstrap(html) {
      const parsed = new DOMParser().parseFromString(html, "text/html");
      for (const node of parsed.head.children) {
        if (node.tagName === "SCRIPT") {
          if (node.hasAttribute("src")) {
            await this.load_script(
              node.getAttribute("src"),
              "wxchannels-liteapp-project-script",
            );
          } else {
            const script = document.createElement("script");
            script.setAttribute(
              "data-n",
              "wxchannels-liteapp-project-inline-script",
            );
            script.textContent = node.textContent;
            document.head.appendChild(script);
          }
        } else if (node.tagName === "LINK" && node.rel === "stylesheet") {
          const link = document.createElement("link");
          link.setAttribute(
            "data-n",
            "wxchannels-liteapp-project-stylesheet",
          );
          link.rel = "stylesheet";
          link.href = new URL(
            node.getAttribute("href"),
            "https://res.wx.qq.com",
          ).href;
          document.head.appendChild(link);
        } else if (node.tagName === "STYLE") {
          const style = document.createElement("style");
          style.setAttribute(
            "data-n",
            "wxchannels-liteapp-project-inline-style",
          );
          style.textContent = node.textContent;
          document.head.appendChild(style);
        }
      }
    },
  };
  window.__wxchannels_liteapp_rewrite__ = model;
  void model.start();
})();
