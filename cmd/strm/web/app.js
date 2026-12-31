"use strict";
const $ = id => document.getElementById(id);
const state = {works: [], selected: null, folders: [], token: null, retry: null, busy: false};
const setStatus = (el, text, error = false) => {
  el.textContent = text;
  el.classList.toggle("error", error);
};
async function api(path, value) {
  const response = await fetch("/ui/api/" + path, {
    method: "POST",
    headers: {"Content-Type": "application/json", "X-Strm-UI": "1"},
    body: JSON.stringify(value),
    credentials: "same-origin",
    cache: "no-store"
  });
  let result;
  try { result = await response.json(); } catch { result = {error: "请求失败（" + response.status + "）"}; }
  if (!response.ok) throw Object.assign(new Error(result.error || "请求失败"), {result});
  return result;
}
function element(tag, text, className) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
}
function busy(value) {
  state.busy = value;
  $("search-button").disabled = value;
  $("preview-button").disabled = value;
  $("confirm-button").disabled = value || !state.token;
  $("retry-button").disabled = value || !state.retry;
  $("back-folder").disabled = value || state.folders.length <= 1;
  $("close-panel").disabled = value;
  $("work").disabled = value;
  for (const button of document.querySelectorAll(".card button, .folder")) button.disabled = value;
}
function resetPreview() {
  state.token = null;
  $("preview").hidden = true;
  state.retry = null;
  $("retry-button").hidden = true;
}
function clearSelection() {
  state.selected = null;
  state.folders = [];
  resetPreview();
  $("transfer-panel").hidden = true;
}
function renderResults(items) {
  $("results").replaceChildren();
  $("results-section").hidden = false;
  $("result-count").textContent = items.length + " 条";
  for (const item of items) {
    const card = element("article", undefined, "card");
    const details = element("div");
    details.append(element("p", item.note || item.url, "card-title"));
    details.append(element("p", item.source || "115 分享", "source"));
    const action = element("button", "转存");
    action.type = "button";
    action.addEventListener("click", () => selectShare(item));
    card.append(details, action);
    $("results").append(card);
  }
  if (!items.length) $("results").append(element("p", "没有找到匹配的 115 分享。", "status"));
}
$("search-form").addEventListener("submit", async event => {
  event.preventDefault();
  if (state.busy) return;
  clearSelection();
  busy(true);
  setStatus($("search-status"), "正在搜索…");
  try {
    const result = await api("search", {title: $("query").value});
    state.works = result.works;
    renderResults(result.candidates);
    setStatus($("search-status"), "选择分享，再确认作品和转存目录。");
  } catch (e) {
    $("results-section").hidden = true;
    setStatus($("search-status"), e.message, true);
  } finally {busy(false);}
});
async function selectShare(item) {
  if (state.busy) return;
  state.selected = item;
  state.folders = [{id:"0",name:"根目录"}];
  resetPreview();
  $("selected-share").textContent = item.note || item.url;
  $("work").replaceChildren();
  const placeholder = element("option", "请选择准确的作品");
  placeholder.value = "";
  $("work").append(placeholder);
  for (const work of state.works) {
    const text = work.title + " · " + (work.year || "年份未知") + " · " + (work.media_type === "movie" ? "电影" : "剧集");
    const option = element("option",text);
    option.value = work.media_type + ":" + work.id;
    $("work").append(option);
  }
  if (state.works.length === 1) $("work").selectedIndex = 1;
  $("transfer-panel").hidden = false;
  $("transfer-panel").scrollIntoView({block:"nearest"});
  await loadFolder();
}
function shareInput() {
  return {url: state.selected.url, password: state.selected.password || "", folder: state.folders.at(-1).id};
}
async function loadFolder() {
  resetPreview();
  busy(true);
  $("folder-path").textContent = state.folders.map(x=>x.name).join(" / ");
  $("folders").replaceChildren();
  setStatus($("transfer-status"),"正在查看分享目录…");
  try {
    const rows = await api("list",shareInput());
    if (!rows.length) setStatus($("transfer-status"),"目录为空。",true);
    else setStatus($("transfer-status"),"如果该目录只属于选中的作品，就预览当前目录；否则进入具体作品文件夹。");
    for (const row of rows) {
      if (row.directory) {
        const b = element("button", undefined,"folder");
        b.type = "button";
        b.append(element("span","▸"),element("span",row.name),element("span","进入"));
        b.addEventListener("click",()=>{if(!state.busy){state.folders.push({id:row.id,name:row.name});loadFolder();}});
        $("folders").append(b);
      } else $("folders").append(element("div",row.name,"file"));
    }
  } catch(e) {setStatus($("transfer-status"),e.message,true);}
  finally {busy(false);}
}
$("back-folder").addEventListener("click",()=>{if(!state.busy&&state.folders.length>1){state.folders.pop();loadFolder();}});
$("close-panel").addEventListener("click",clearSelection);
$("work").addEventListener("change",resetPreview);
$("preview-button").addEventListener("click",async()=>{
  if(state.busy||!state.selected)return;
  if(!$("work").value){setStatus($("transfer-status"),"请先选择准确的作品。",true);return;}
  resetPreview();busy(true);
  setStatus($("transfer-status"),"正在生成只读预览…");
  try{
    const p=await api("preview",{...shareInput(), work:$("work").value});
    state.token=p.token;
    $("preview-title").textContent=p.title + "（" + p.year + "） · " + p.paths.length + " 个文件 · " + p.category;
    $("preview-paths").replaceChildren(...p.paths.map(path=>element("li",path)));
    $("preview").hidden=false;
    setStatus($("transfer-status"),"预览未修改网盘。确认后执行转存与本地同步。");
  }catch(e){setStatus($("transfer-status"),e.message,true);}finally{busy(false);}
});
async function confirm(token,retry) {
  if(state.busy||!token)return;
  state.token=null;state.retry=null;busy(true);
  $("retry-button").hidden=true;
  setStatus($("transfer-status"),retry?"正在重试本地同步…":"正在转存、验证并同步。请保持页面打开…");
  try{
    const result=await api("confirm",{token});
    setStatus($("transfer-status"),"入库完成 · "+result.count+" 个文件"+(result.refresh?" · 已请求媒体库刷新":""));
  }catch(e){
    if(e.result?.stage==="busy"){
      setStatus($("transfer-status"),e.message,true);
      if(retry){state.retry=token;$("retry-button").hidden=false;}else state.token=token;
    }else if(e.result?.stage==="transferred"){
      setStatus($("transfer-status"),"网盘已转存完成，本地同步失败："+e.message,true);
      state.retry=e.result.retry || null;$("retry-button").hidden=!state.retry;
    }else setStatus($("transfer-status"),e.message+"。请先检查目标目录，不要盲目重复转存。",true);
  }finally{busy(false);}
}
$("confirm-button").addEventListener("click",()=>confirm(state.token,false));
$("retry-button").addEventListener("click",()=>confirm(state.retry,true));
