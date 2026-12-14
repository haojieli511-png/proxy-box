(function (root) {
  "use strict";

  // Keep node identity separate from presentation. Only these keys can
  // select a local flag asset. The UK filter predates the ISO code GB.
  var definitions = [
    ["hk", "香港", "Hong Kong|港\\d|HKTJ|HKBN|HKIX|HGC|HKT"],
    ["mo", "澳门", "澳門|Macao|Macau"],
    ["tw", "台湾", "台灣|Taiwan|台北|臺北|新北|彰化|高雄|Taipei"],
    ["jp", "日本", "Japan|东京|東京|大阪|埼玉|福冈|Tokyo|Osaka|Fukuoka"],
    ["sg", "新加坡", "Singapore|狮城|獅城"],
    ["my", "马来西亚", "馬來西亞|大马|大馬|吉隆坡|Malaysia|Kuala Lumpur"],
    ["us", "美国", "美國|United States|America|USA|洛杉矶|洛杉磯|硅谷|圣何塞|西雅图|纽约|紐約|芝加哥|达拉斯|旧金山|Los Angeles|San Jose|Seattle|New York|Chicago|Dallas|San Francisco"],
    ["kr", "韩国", "韓國|South Korea|Korea|首尔|首爾|Seoul|釜山|Busan"],
    ["gb", "英国", "英國|United Kingdom|Britain|England|伦敦|倫敦|London|UK"],
    ["de", "德国", "德國|Germany|法兰克福|Frankfurt|柏林|Berlin"],
    ["fr", "法国", "法國|France|巴黎|Paris"],
    ["nl", "荷兰", "荷蘭|Netherlands|Amsterdam|阿姆斯特丹"],
    ["ca", "加拿大", "Canada|温哥华|溫哥華|多伦多|Vancouver|Toronto|Montreal"],
    ["au", "澳大利亚", "澳洲|澳大利亞|Australia|悉尼|雪梨|墨尔本|Sydney|Melbourne"],
    ["nz", "新西兰", "紐西蘭|New Zealand|奥克兰|Auckland"],
    ["cn", "中国大陆", "中國大陸|China|大陆|北京|上海|广州|深圳|Beijing|Shanghai|Guangzhou|Shenzhen"],
    ["th", "泰国", "泰國|Thailand|曼谷|Bangkok"],
    ["vn", "越南", "Vietnam|河内|胡志明|Hanoi|Ho Chi Minh"],
    ["ph", "菲律宾", "菲律賓|Philippines|马尼拉|Manila"],
    ["id", "印度尼西亚", "印尼|印度尼西亞|Indonesia|雅加达|Jakarta"],
    ["in", "印度", "India|孟买|新德里|班加罗尔|Mumbai|Delhi|Bangalore"],
    ["bd", "孟加拉国", "孟加拉|Bangladesh|Dhaka"],
    ["pk", "巴基斯坦", "Pakistan|Karachi"],
    ["kh", "柬埔寨", "Cambodia|金边|Phnom Penh"],
    ["mm", "缅甸", "Myanmar|仰光|Yangon"],
    ["mn", "蒙古", "Mongolia|乌兰巴托"],
    ["np", "尼泊尔", "Nepal"],
    ["lk", "斯里兰卡", "Sri Lanka"],
    ["kz", "哈萨克斯坦", "Kazakhstan|Almaty"],
    ["ru", "俄罗斯", "俄羅斯|Russia|莫斯科|Moscow|圣彼得堡"],
    ["ua", "乌克兰", "烏克蘭|Ukraine|基辅|Kyiv"],
    ["tr", "土耳其", "Turkey|Türkiye|伊斯坦布尔|Istanbul"],
    ["ae", "阿联酋", "阿聯酋|United Arab Emirates|UAE|迪拜|杜拜|Dubai"],
    ["sa", "沙特阿拉伯", "沙特|Saudi Arabia|Riyadh"],
    ["il", "以色列", "Israel|特拉维夫|Tel Aviv"],
    ["eg", "埃及", "Egypt|Cairo|开罗"],
    ["za", "南非", "South Africa|约翰内斯堡|Johannesburg"],
    ["ng", "尼日利亚", "Nigeria|Lagos"],
    ["ke", "肯尼亚", "Kenya|Nairobi"],
    ["br", "巴西", "Brazil|圣保罗|Sao Paulo|São Paulo"],
    ["ar", "阿根廷", "Argentina|Buenos Aires"],
    ["cl", "智利", "Chile|Santiago"],
    ["co", "哥伦比亚", "Colombia|Bogota"],
    ["mx", "墨西哥", "Mexico"],
    ["ch", "瑞士", "Switzerland|苏黎世|Zurich|日内瓦|Geneva"],
    ["se", "瑞典", "Sweden|斯德哥尔摩|Stockholm"],
    ["fi", "芬兰", "芬蘭|Finland|赫尔辛基|Helsinki"],
    ["no", "挪威", "Norway|奥斯陆|Oslo"],
    ["dk", "丹麦", "丹麥|Denmark|哥本哈根|Copenhagen"],
    ["pl", "波兰", "波蘭|Poland|华沙|Warsaw"],
    ["it", "意大利", "義大利|Italy|米兰|罗马(?!尼亚)|Milan|Rome"],
    ["es", "西班牙", "Spain|马德里|巴塞罗那|Madrid|Barcelona"],
    ["pt", "葡萄牙", "Portugal|里斯本|Lisbon"],
    ["ie", "爱尔兰", "愛爾蘭|Ireland|都柏林|Dublin"],
    ["lu", "卢森堡", "Luxembourg"],
    ["at", "奥地利", "奧地利|Austria|维也纳|Vienna"],
    ["be", "比利时", "Belgium|布鲁塞尔|Brussels"],
    ["cz", "捷克", "Czechia|Czech Republic|布拉格|Prague"],
    ["hu", "匈牙利", "Hungary|布达佩斯|Budapest"],
    ["ro", "罗马尼亚", "Romania|Bucharest"],
    ["gr", "希腊", "Greece|雅典|Athens"],
    ["bg", "保加利亚", "Bulgaria|Sofia"],
    ["is", "冰岛", "Iceland"],
    ["ee", "爱沙尼亚", "Estonia"],
    ["lv", "拉脱维亚", "Latvia"],
    ["lt", "立陶宛", "Lithuania"],
    ["eu", "欧洲", "歐洲|Europe"]
  ];

  var meta = Object.create(null);
  var order = [];
  var emoji = Object.create(null);
  var territories = definitions.map(function (entry) {
    var code = entry[0], key = code === "gb" ? "uk" : code;
    order.push(key);
    meta[key] = { code: code.toUpperCase(), name: entry[1] };
    // Each pair of regional indicators encodes an ISO alpha-2 code.
    var flag = String.fromCodePoint(0x1f1e6 + code.charCodeAt(0) - 97, 0x1f1e6 + code.charCodeAt(1) - 97);
    emoji[flag] = key;
    var names = (entry[1] + "|" + entry[2]).split("|").map(function (s) {
      return /^[A-Za-z]/.test(s) ? "(?:^|[^a-z])" + s.replace(/ /g, "[\\s_-]*") + "(?![a-z])" : s;
    });
    return { key: key, names: new RegExp(names.join("|"), "i") };
  });
  order.push("other");
  meta.other = { code: "··", name: "其他" };

  var flagPair = /[\u{1f1e6}-\u{1f1ff}]{2}/u;
  var infoLine = /流量|到期|过期|過期|剩余|剩餘|重置|套餐|官网|官網|traffic\s*left|expires?\b|expiry\b|有效期|\d\s*(?:GB|TB)\b/i;
  var utility = /^(?:DIRECT|REJECT|REJECT-DROP|COMPATIBLE|PASS|GLOBAL|PROXY|⚡\s*(?:AUTO|AI-AUTO)|🤖 AI-IDE|PB-PIN-.*)$/i;

  function match(text) {
    var pair = text.match(flagPair);
    if (pair) return emoji[pair[0]] || "other";
    for (var i = 0; i < territories.length; i++) {
      if (territories[i].names.test(text)) return territories[i].key;
    }
    // Avoid interpreting words such as "in", "it", "my" as region codes.
    var codes = text.match(/[a-z]+/gi) || [];
    for (var j = 0; j < codes.length; j++) {
      var word = codes[j], key = word.toLowerCase();
      if (key === "gb") key = "uk";
      if (key.length !== 2 || !meta[key]) continue;
      if (/^(in|it|my|at|be|no|is|id|sa)$/.test(key) && word !== word.toUpperCase() &&
          !new RegExp("^" + key + "(?:$|[-_ ]*\\d)", "i").test(text)) continue;
      return key;
    }
    return "";
  }

  function detect(name) {
    var text = String(name || "").trim();
    if (!text || utility.test(text)) return "";
    // Multi-provider names have an added "[subscription] " prefix.
    var bare = text.replace(/^\[[^\]]+\]\s+/, "");
    if (infoLine.test(bare)) return "other";
    // A bracketed code like "[HK] 01" can itself be the location.
    // Never inherit a country from an arbitrary subscription title.
    var found = match(bare);
    if (!found && bare !== text && /^\[[a-z]{2,3}\]/i.test(text)) found = match(text);
    return found || "other";
  }

  function badge(key) {
    var region = meta[key];
    if (!region || key === "other") return "";
    return '<span role="img" class="flag" aria-label="' + region.name + '" title="' + region.name +
      ' · ' + region.code + '" style="background-image:url(flags/' + region.code.toLowerCase() + '.svg)"></span>';
  }

  function label(name, key) {
    var raw = String(name || "");
    var pair = raw.match(flagPair);
    if (!pair || emoji[pair[0]] !== key) return raw;
    var prefix = raw.slice(0, pair.index);
    var tail = raw.slice(pair.index + pair[0].length).replace(/^\uFE0F?\s*[|｜·•:：-]?\s*/, "");
    return (prefix + tail).trim() || meta[key].name;
  }

  var api = { meta: meta, order: order, detect: detect, badge: badge, label: label };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  if (root) root.PBRegions = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
