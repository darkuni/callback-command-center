// The Terminal tab: a shell on the phone.
(()=>{
let term,fit,id="",ctl=null,isRoot=false,queue=Promise.resolve(),pend="",want=null,keys=[],lastOut=0;
const send=(path,body)=>fetch("api/term/"+path,{method:"POST",headers:{"X-Token":token},body:JSON.stringify(body)});
const say=t=>$("termnote").textContent=t;
// Keys are sent one request at a time so that they arrive in order.
function type(d){if(!id)return;pend+=d;const me=id;queue=queue.then(async()=>{if(!pend||me!=id)return;const x=pend;pend="";try{await send("type",{id:me,data:x})}catch{}})}
function build(){if(term)return;
 term=new Terminal({fontFamily:"ui-monospace,Menlo,Consolas,'DejaVu Sans Mono',monospace",fontSize:14,scrollback:8000,cursorBlink:true,theme:{background:"#0f1115",foreground:"#e7e8ec",cursor:"#7db2ff",selectionBackground:"#36588a"}});
 fit=new FitAddon.FitAddon;term.loadAddon(fit);term.open($("term"));fit.fit();
 term.onData(type);term.onResize(({cols,rows})=>id&&send("size",{id,cols,rows}).catch(()=>{}));
 // Ctrl+C copies when text is selected and interrupts when none is.
 term.attachCustomKeyEventHandler(e=>{const k=e.key.toLowerCase();if(e.type!="keydown"||!(e.ctrlKey||e.metaKey))return true;
  if(k=="c"&&(term.hasSelection()||e.shiftKey)){e.preventDefault();if(term.hasSelection()){navigator.clipboard.writeText(term.getSelection());term.clearSelection()}return false}
  return k!="v"});
 new ResizeObserver(()=>{if(!$("p_term").hidden)fit.fit()}).observe($("term"))}
async function start(root,path){if(!linked)return;stop();build();term.reset();fit.fit();isRoot=root;const c=ctl=new AbortController;show();say("Opening...");
 try{const r=await fetch("api/term/open",{method:"POST",headers:{"X-Token":token},signal:c.signal,body:JSON.stringify({root,path:path||"",cols:term.cols,rows:term.rows})});
  if(!r.ok)throw Error((await r.json()).error);
  if(ctl!=c)return;id=r.headers.get("X-Term");pend="";lastOut=0;show();say(root?"Root shell. Everything you type here runs with full control of the phone.":"");term.focus();
  const rd=r.body.getReader();for(;;){const{done,value}=await rd.read();if(done||ctl!=c)break;lastOut=Date.now();await new Promise(y=>term.write(value,y))}
  if(ctl==c){ended();say("The shell has ended. Open a new one to go on.")}}
 catch(e){if(ctl==c){ended();say(e instanceof TypeError?"The connection was lost.":e.message)}}}
function ended(){id="";ctl=null;show()}
function stop(){if(ctl){const c=ctl;ctl=null;id="";c.abort()}}
function show(){$("tuser").disabled=$("troot").disabled=!linked;$("tclose").disabled=!ctl;$("p_term").classList.toggle("root",!!ctl&&isRoot);if(!linked)say("Connect to the phone above to open a shell.")}
$("tuser").onclick=()=>start(false);$("troot").onclick=()=>start(true);$("tclose").onclick=()=>{stop();show();say("Closed.")};
// ---- script hotkeys: click to run, hold to reprogram, like a car radio ----
const wait=n=>new Promise(y=>setTimeout(y,n));
async function run(k){if(!linked){say("Connect to the phone first.");return}
 if(!ctl)start(false);
 // A new shell needs a moment to reach its prompt.
 const c=ctl;for(let i=0;i<80&&ctl==c&&(!id||!lastOut||Date.now()-lastOut<250&&i<40);i++)await wait(50);
 if(!id||ctl!=c)return;
 if(term.buffer.active.type=="alternate"){say("Close the full-screen program first, then press "+k.name+".");return}
 say(isRoot?"Root shell. Everything you type here runs with full control of the phone.":"");
 // One plain line is typed as it is. Anything longer goes over as one piece,
 // so that tabs, prompts and programs that read input cannot garble it.
 const s=k.script.trim();let line=s;
 if(/[\n\t]/.test(s)){const b=new TextEncoder().encode(s);let t="";for(const x of b)t+=String.fromCharCode(x);line='eval "$(echo '+btoa(t)+' | base64 -d)" # '+k.name.replace(/[\x00-\x1f!]/g," ")}
 type("\x15"+line+"\r");term.focus()} // Ctrl+U clears a half-typed line
async function keep(l){const r=await post("hotkeys",l);keys=r.hotkeys;draw()}
function edit(i){const k=keys[i]||{name:"",script:""},isNew=!keys[i],d=document.createElement("dialog");d.className="fd";
 d.innerHTML='<form method="dialog"><h3></h3><label class="fl">Name<input maxlength="40" autocomplete="off"></label><label class="fl">Script<textarea class="scr" spellcheck="false"></textarea></label><p class="note">Runs in the shell that is open, line by line, exactly as written. In a root shell it runs as root. It is saved as plain text, so do not put passwords in it.</p><p class="bad" role="alert"></p><div class="btns"></div></form>';
 const q=s=>d.querySelector(s),n=q("input"),t=q("textarea"),b=q(".btns");q("h3").textContent=isNew?"New script button":"Change script button";n.value=k.name;t.value=k.script;
 const dirty=()=>n.value!=k.name||t.value!=k.script,leave=()=>{if(!dirty()||confirm("Close without saving this script?"))d.close()};
 const add=(x,f,c="")=>{const e=document.createElement("button");e.type="button";e.textContent=x;e.className=c;e.onclick=f;b.append(e);return e};
 const go=async(l,close=true)=>{try{await keep(l);if(close)d.close();return true}catch(e){q(".bad").textContent=e.message}};
 if(!isNew){const move=(x,y)=>{const e=add(x,async()=>{const l=[...keys];[l[i],l[i+y]]=[l[i+y],l[i]];if(await go(l,false)){i+=y;ends()}});return e};
  add("Delete",()=>{if(confirm("Delete the "+k.name+" button?"))go(keys.filter((_,x)=>x!=i))},"red");
  const l=move("\u2190",-1),r=move("\u2192",1);l.title="Move left";r.title="Move right";var ends=()=>{l.disabled=!i;r.disabled=i==keys.length-1};ends();
  const g=document.createElement("span");g.style.flex=1;b.append(g)}
 add("Cancel",leave);const save=add("Save",()=>{if(!n.value.trim()||!t.value.trim()){q(".bad").textContent="Give it a name and a script.";return}const l=[...keys];l[isNew?l.length:i]={name:n.value,script:t.value};go(l)},"main");
 q("form").onsubmit=e=>{e.preventDefault();save.click()};d.oncancel=e=>{e.preventDefault();leave()};d.onclose=()=>{d.remove();term&&id&&term.focus()};
 document.body.append(d);d.showModal();n.focus()}
function draw(){const h=$("hotkeys");h.replaceChildren(...keys.map((k,i)=>{const b=document.createElement("button");b.type="button";
  if(i<9){const n=document.createElement("kbd");n.textContent=i+1;b.append(n)}b.append(k.name);b.title=k.script.slice(0,400)+"\n\nHold or right-click to change";
  let timer=0,held=false;const off=()=>{clearTimeout(timer);b.classList.remove("hold")};
  b.onpointerdown=e=>{if(e.button)return;held=false;b.classList.add("hold");timer=setTimeout(()=>{held=true;off();edit(i)},700)};
  b.onpointerup=b.onpointerleave=b.onpointercancel=off;
  b.onclick=()=>{if(held){held=false;return}run(k)};b.oncontextmenu=e=>{e.preventDefault();off();if(!held)edit(i)};
  b.onkeydown=e=>{if(e.key=="F2"){e.preventDefault();edit(i)}};return b}));
 const a=document.createElement("button");a.type="button";a.className="add";a.textContent="+";a.title="Add a script button";a.setAttribute("aria-label","Add a script button");a.onclick=()=>edit(keys.length);h.append(a)}
addEventListener("keydown",e=>{if($("p_term").hidden||!e.altKey||e.ctrlKey||e.metaKey||e.shiftKey||document.querySelector("dialog[open]"))return;const m=/^Digit([1-9])$/.exec(e.code),k=m&&keys[m[1]-1];if(k){e.preventDefault();e.stopPropagation();run(k)}},true);

// Ctrl+W closes a browser tab, and people press it in shells.
addEventListener("beforeunload",e=>{if(id)e.preventDefault()});
window.termTab={hotkeys(l){keys=l||[];draw()},
 shown(){document.body.classList.add("wide");if(want){const w=want;want=null;start(w.root,w.path)}else if(linked&&!ctl&&!term)start(false);else{term&&(fit.fit(),term.focus());show()}},
 connected(){stop();show();if(linked){say("");if(!$("p_term").hidden)start(false)}},stop,
 at(root,path){want={root,path};$("tabs").querySelector("[data-t=term]").click()}};
show()})();
