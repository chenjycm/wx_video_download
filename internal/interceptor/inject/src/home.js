/**
 * @file 首页推荐
 */

async function __wx_insert_download_btn_to_home_page() {
  var $container = await WXU.find_elm(function () {
    return document.querySelector(".slides-scroll");
  });
  if (!$container) {
    return false;
  }
  var cssText = $container.style.cssText;
  var re = /translate3d\([0-9]{1,}px, {0,1}-{0,1}([0-9]{1,})%/;
  var matched = cssText.match(re);
  var idx = matched ? Number(matched[1]) / 100 : 0;
  var $item = document.querySelectorAll(".slides-item")[idx];
  var $existing_download_btn = $item.querySelector(".download-icon");
  if ($existing_download_btn) {
    return false;
  }
  var $elm3 = await WXU.find_elm(
    () => $item.getElementsByClassName("click-box op-item")[0],
  );
  if (!$elm3) {
    return false;
  }
  const $parent = $elm3.parentElement;
  if ($parent) {
    const $btn = download_btn2();
    __wx_attach_download_dropdown_menu($btn);
    $btn.onclick = __wx_download_btn_handler;
    $parent.appendChild($btn);
    return true;
  }
  __wx_render_sider_tools();
  return false;
}

/**
 * 在首页右侧添加悬浮下载按钮
 */
function __wx_render_sider_tools() {
  const $fixed_sider = document.createElement("div");
  $fixed_sider.className = "wx-sider";
  const $sider_bg = document.createElement("div");
  $sider_bg.className = "wx-sider-bg";
  const $tools = document.createElement("div");
  $tools.className = "wx-sider-tools";
  const $btn = document.createElement("div");
  $btn.className = "wx-sider-tools-btn";
  $btn.innerHTML = download_icon1;
  $btn.onclick = __wx_download_btn_handler;
  __wx_attach_download_dropdown_menu($btn);
  document.body.appendChild($fixed_sider);
  $fixed_sider.appendChild($sider_bg);
  $fixed_sider.appendChild($tools);
  $tools.appendChild($btn);
}

(() => {
  insert_channels_style();
  var error_tip_timer = setTimeout(() => {
    WXU.error({ msg: "没有获取到视频详情", alert: 0 });
  }, 5000);
  var home_page_mounted = false;
  var home_feeds = [];
  var home_feed_watcher_started = false;
  var last_home_feed_index = -1;
  var last_home_feed_id = "";

  function __wx_get_home_feed_index() {
    var $container = document.querySelector(".slides-scroll");
    if (!$container) {
      return -1;
    }
    var css_text = `${$container.style.transform || ""} ${$container.style.cssText || ""}`;
    var matched = css_text.match(
      /translate3d\([^,]+,\s*(-?\d+(?:\.\d+)?)%/,
    );
    if (!matched) {
      return -1;
    }
    var percent = Number(matched[1]);
    if (!Number.isFinite(percent)) {
      return -1;
    }
    return Math.max(0, Math.round(Math.abs(percent) / 100));
  }

  function __wx_report_home_feed(feed) {
    if (!feed || feed.id === last_home_feed_id) {
      return;
    }
    last_home_feed_id = feed.id;
    WXU.set_cur_video();
    WXU.set_feed(feed);
    __wx_insert_download_btn_to_home_page();
  }

  function __wx_watch_home_feed_switch() {
    if (home_feed_watcher_started) {
      return;
    }
    home_feed_watcher_started = true;
    setInterval(() => {
      var index = __wx_get_home_feed_index();
      if (index < 0 || index === last_home_feed_index) {
        return;
      }
      last_home_feed_index = index;
      __wx_report_home_feed(home_feeds[index]);
    }, 600);
  }

  WXU.onFetchFeedProfile((feed) => {
    console.log("[main.js]捕获视频详情事件", home_page_mounted);
    home_page_mounted = true;
    home_feeds = [feed];
    last_home_feed_index = 0;
    last_home_feed_id = feed.id;
    WXU.set_cur_video();
    WXU.set_feed(feed);
    clearTimeout(error_tip_timer);
    error_tip_timer = null;
    __wx_insert_download_btn_to_home_page();
  });
  WXU.onPCFlowLoaded((feeds) => {
    console.log("[main.js]首页推荐列表已加载", home_page_mounted);
    var loaded_feeds = Array.isArray(feeds) ? feeds : [];
    loaded_feeds.forEach((feed) => {
      if (feed && feed.id) {
        var existing_index = home_feeds.findIndex((item) => item.id === feed.id);
        if (existing_index >= 0) {
          home_feeds[existing_index] = feed;
        } else {
          home_feeds.push(feed);
        }
      }
    });
    __wx_watch_home_feed_switch();
    if (home_page_mounted) {
      return;
    }
    home_page_mounted = true;
    WXU.set_cur_video();
    WXU.set_feed(feeds[0]);
    clearTimeout(error_tip_timer);
    error_tip_timer = null;
    __wx_insert_download_btn_to_home_page();
  });
  WXU.onGotoNextFeed((feed) => {
    console.log("[main.js]切换到下一个视频");
    __wx_report_home_feed(feed);
  });
  WXU.onGotoPrevFeed((feed) => {
    console.log("[main.js]切换到上一个视频");
    __wx_report_home_feed(feed);
  });
  WXU.onHomeFeedChanged((feed) => {
    console.log("[main.js]首页视频已切换");
    __wx_report_home_feed(feed);
  });
  WXE.onFeed((feed) => {
    console.log("[main.js]捕获视频对象事件");
    WXU.set_feed(feed);
  });
})();
