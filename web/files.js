// The Files tab: two panes, each showing this computer or the phone.
(()=>{
const el=(t,c,x)=>{const e=document.createElement(t);if(c)e.className=c;if(x!=null)e.textContent=x;return e};
const btn=(t,f,c)=>{const b=el("button",c||"",t);b.type="button";b.onclick=f;return b};
const PIC=/\.(png|jpe?g|gif|webp|bmp|svg|avif|ico)$/i,TYPES={svg:"image/svg+xml",jpg:"image/jpeg",ico:"image/x-icon"};
let root=false,hidden=false,act=0,job=null,poll=0,busy=false;
async function api(path,body={}){let r;
 try{r=await fetch("api/files/"+path,{method:"POST",headers:{"X-Token":token},body:body instanceof FormData?body:JSON.stringify(body)})}catch{throw Error("Callback Command Center has closed. Start it again.")}
 if(path=="picture"&&r.ok)return r.arrayBuffer();
 const j=await r.json();if(!r.ok)throw Error(j.error);return j}

// ---- questions ----
// ask shows a dialog and resolves to the value of the button pressed, or null.
function ask(title,parts,buttons,input){return new Promise(done=>{
 const d=el("dialog","fd"),f=el("form"),i=input!=null?el("input"):null;f.method="dialog";f.append(el("h3","",title));
 for(const p of parts)f.append(p instanceof Node?p:el("p","",p));
 if(i){i.value=input;i.autocomplete="off";i.spellcheck=false;i.setAttribute("aria-label",title);f.append(i)}
 const b=el("div","btns");let v=null;
 b.append(btn(buttons.length?"Cancel":"OK",()=>d.close()));
 buttons.forEach(([t,x,c],n)=>{const k=btn(t,()=>{v=i?i.value:x;d.close()},c);if(n==buttons.length-1)k.dataset.main=1;b.append(k)});
 f.append(b);d.append(f);document.body.append(d);
 f.onsubmit=e=>{e.preventDefault();if(i)b.querySelector("[data-main]").click()};
 d.onclose=()=>{d.remove();done(v);P[act].rows.focus()};d.showModal();
 if(i){i.focus();const n=i.value.lastIndexOf(".");i.setSelectionRange(0,n>0?n:i.value.length)}else b.firstChild.focus()})}
const listOf=a=>{const u=el("ul");for(const n of a.slice(0,50))u.append(el("li","",n));if(a.length>50)u.append(el("li","","and "+(a.length-50)+" more"));return u};
const oops=e=>ask("That did not work",[e.message],[]);
const things=n=>n==1?"1 item":n+" items";

// ---- a pane ----
class Pane{
 constructor(i,side){this.i=i;this.side=side;this.path={pc:"",phone:""};this.all=[];this.view=[];this.sel=new Set;this.cur=-1;this.key="name";this.up=true;this.seq=0;
  const b=this.box=el("div","pn"),top=el("div","top"),seg=el("span","seg");
  this.sides={pc:btn("This computer",()=>this.to("pc")),phone:btn("Phone",()=>this.to("phone"))};seg.append(this.sides.pc,this.sides.phone);
  this.addr=el("input");this.addr.spellcheck=false;this.addr.setAttribute("aria-label","Folder");this.addr.onkeydown=e=>{if(e.key=="Enter"){this.go(this.addr.value);this.rows.focus()}if(e.key=="Escape"){this.addr.value=this.path[this.side];this.rows.focus()}};
  this.upb=btn("Up",()=>this.goUp());this.upb.title="Folder above (Backspace)";const re=btn("Refresh",()=>this.load());
  top.append(seg,el("span","rootmark","ROOT"),this.upb,this.addr,re);
  this.places=el("div","places");this.cols=el("div","cols");
  for(const[k,t]of[["name","Name"],["size","Size"],["time","Changed"]])this.cols.append(btn(t,()=>{this.up=this.key==k?!this.up:k=="name";this.key=k;this.show()}));
  this.rows=el("div","rows");this.rows.tabIndex=0;this.rows.setAttribute("role","listbox");this.rows.setAttribute("aria-multiselectable","true");this.rows.setAttribute("aria-label",i?"Right pane":"Left pane");this.foot=el("div","foot");
  b.append(top,this.places,this.cols,this.rows,this.foot);b.addEventListener("pointerdown",()=>setAct(i));b.addEventListener("focusin",()=>setAct(i));
  this.rows.onclick=e=>{const r=e.target.closest(".row1");if(!r){this.sel.clear();this.mark();return}this.pick(+r.dataset.i,e)};
  this.rows.ondblclick=e=>{const r=e.target.closest(".row1");if(r&&!e.ctrlKey&&!e.metaKey&&!e.shiftKey)this.enter(+r.dataset.i)};
  this.rows.onkeydown=e=>this.typed(e);dnd(this)}
 get where(){return{side:this.side,root:this.side=="phone"&&root,path:this.path[this.side]}}
 get ready(){return this.side=="pc"||linked}
 get chosen(){return this.view.filter(e=>this.sel.has(e.name))}
 to(s){if(this.side==s)return;this.side=s;this.start()}
 async start(){this.sel.clear();this.all=[];this.places.replaceChildren();
  if(!this.ready){this.seq++;this.show();return}
  const s=this.side;
  try{const ps=await api("places",this.where);if(s!=this.side)return;
   this.places.replaceChildren(...ps.map(p=>{const b=btn(p.name,()=>this.go(p.path));b.title=p.path;return b}));
   await this.go(this.path[s]||ps[0]?.path||"/")}
  catch(e){this.fail(e)}}
 fail(e){this.all=[];this.view=[];this.sel.clear();this.cur=-1;this.rows.replaceChildren(el("div","empty",e.message));this.foot.textContent="";bar()}
 async go(p,focus){const n=++this.seq,s=this.side,moved=p!=this.path[s];this.foot.textContent="Opening...";
  try{const r=await api("list",{...this.where,path:p});if(n!=this.seq||s!=this.side)return;
   this.path[s]=r.path;this.parent=r.parent;this.all=r.entries;if(moved){this.sel.clear();this.cur=0}
   const have=new Set(r.entries.map(e=>e.name));for(const x of this.sel)if(!have.has(x))this.sel.delete(x);
   this.show();if(focus!=null){this.cur=this.view.findIndex(e=>e.name==focus);if(this.cur>=0){this.sel=new Set([focus]);this.mark(true)}else this.cur=0}else if(moved)this.rows.scrollTop=0}
  catch(e){if(n!=this.seq||s!=this.side)return;
   if(this.all.length||moved&&this.path[s]){this.show();oops(e)}else{this.path[s]=this.path[s]||p;this.fail(e)}}}
 load(focus){return this.ready?this.go(this.path[this.side],focus):this.show()}
 goUp(){if(this.parent)this.go(this.parent,this.path[this.side].replace(/[\\/]+$/,"").split(this.side=="pc"?/[\\/]/:"/").pop())}
 enter(i){const e=this.view[i];if(!e)return;if(e.dir){const s=this.path[this.side],q=this.side=="pc"&&/^[A-Za-z]:|^\\\\/.test(s)?"\\":"/";this.go(s.replace(/[\\/]$/,"")+q+e.name)}else{this.sel=new Set([e.name]);this.cur=i;this.mark();open(this,e,false)}}
 show(){this.box.classList.toggle("root",this.side=="phone"&&root&&linked);for(const s in this.sides)this.sides[s].classList.toggle("on",s==this.side);
  this.addr.value=this.ready?this.path[this.side]:"";this.addr.disabled=!this.ready;this.upb.disabled=!this.ready||!this.parent;
  [...this.cols.children].forEach((b,n)=>{const k=["name","size","time"][n];b.textContent=["Name","Size","Changed"][n]+(k==this.key?this.up?" \u25b4":" \u25be":"")});
  if(!this.ready){this.view=[];this.rows.replaceChildren(el("div","empty","Connect to the phone above to see its files."));this.foot.textContent="";bar();return}
  const curName=this.view[this.cur]?.name,cmp=new Intl.Collator(undefined,{numeric:true,sensitivity:"base"}),k=this.key,m=this.up?1:-1;
  this.view=this.all.filter(e=>hidden||!e.hidden).sort((a,b)=>b.dir-a.dir||(k=="name"?0:(a[k]-b[k])*m)||cmp.compare(a.name,b.name)*(k=="name"?m:1));
  const seen=new Set(this.view.map(e=>e.name));for(const x of this.sel)if(!seen.has(x))this.sel.delete(x);
  this.cur=Math.max(0,Math.min(this.view.length-1,curName!=null&&seen.has(curName)?this.view.findIndex(e=>e.name==curName):this.cur));
  const f=document.createDocumentFragment();
  this.view.forEach((e,i)=>{const r=el("div","row1"+(e.dir?" d":"")+(e.hidden?" h":"")),n=el("span","n");n.append(el("i","",e.dir?"\u25b8":e.special?"\u25c7":"\u00b7"),e.name+(e.link?" \u2192":""));
   r.dataset.i=i;r.draggable=true;r.setAttribute("role","option");n.title=e.name+(e.link?" (link)":"")+"\n"+e.mode+(e.owner?"  "+e.owner:"");
   r.append(n,el("span","s",e.dir?"":e.link&&!e.size?"link":human(e.size)),el("span","t",when(e.time)));f.append(r)});
  this.rows.replaceChildren(f);if(!this.view.length)this.rows.append(el("div","empty",this.all.length?"Everything in this folder is hidden.":"This folder is empty."));this.mark()}
 mark(scroll){for(const r of this.rows.children){if(!r.dataset.i)continue;const s=this.sel.has(this.view[r.dataset.i].name);r.classList.toggle("sel",s);r.setAttribute("aria-selected",s);r.classList.toggle("cur",+r.dataset.i==this.cur)}
  if(scroll)this.rows.children[this.cur]?.scrollIntoView({block:"nearest"});
  const c=this.chosen,z=c.reduce((n,e)=>n+e.size,0),h=this.all.length-this.view.length;
  this.foot.textContent=c.length?things(c.length)+" selected"+(z?", "+human(z):""):things(this.view.length)+(h?", ":"");if(h&&!c.length){const b=btn(h+" hidden - show",()=>setHidden(true),"lnk");this.foot.append(b)}bar()}
 pick(i,e){const n=this.view[i].name;
  if(e.shiftKey){const a=this.anchor??this.cur;this.sel=new Set(this.view.slice(Math.min(a,i),Math.max(a,i)+1).map(x=>x.name))}
  else{if(e.ctrlKey||e.metaKey)this.sel.has(n)?this.sel.delete(n):this.sel.add(n);else this.sel=new Set([n]);this.anchor=i}
  this.cur=i;this.mark()}
 typed(e){const step={ArrowDown:1,ArrowUp:-1,PageDown:15,PageUp:-15,Home:-1e9,End:1e9}[e.key];
  if(step){e.preventDefault();if(!this.view.length)return;const i=Math.max(0,Math.min(this.view.length-1,this.cur+step));this.pick(i,{shiftKey:e.shiftKey});this.mark(true);return}
  const k=e.key,c=e.ctrlKey||e.metaKey;let hit=true;
  if(k=="Enter")this.enter(this.cur);else if(k=="Backspace")this.goUp();
  else if(k=="Tab"&&!e.shiftKey)P[1-this.i].rows.focus();
  else if((k==" "||k=="Insert")&&this.view[this.cur]){const n=this.view[this.cur].name;this.sel.has(n)?this.sel.delete(n):this.sel.add(n);if(k=="Insert")this.cur=Math.min(this.view.length-1,this.cur+1);this.anchor=this.cur;this.mark(true)}
  else if(c&&k.toLowerCase()=="a"){this.sel=new Set(this.view.map(x=>x.name));this.mark()}
  else if(k=="Escape"){this.sel.clear();this.mark()}
  else if(k.length==1&&!c&&!e.altKey){clearTimeout(this.tt);this.tb=(this.tb||"")+k.toLowerCase();this.tt=setTimeout(()=>this.tb="",800);const i=this.view.findIndex(x=>x.name.toLowerCase().startsWith(this.tb));if(i>=0){this.pick(i,{});this.mark(true)}}
  else hit=false;
  if(hit){e.preventDefault();e.stopPropagation()}}
}
const when=t=>{const d=new Date(t*1e3),p=n=>String(n).padStart(2,"0");return d.getFullYear()+"-"+p(d.getMonth()+1)+"-"+p(d.getDate())+" "+p(d.getHours())+":"+p(d.getMinutes())};

// ---- the buttons ----
const B={};
function bar(){const p=P[act],o=P[1-act];if(!p||!o)return;const c=p.chosen,run=busy||job&&job.running,one=c.length==1,file=one&&!c[0].dir&&!c[0].special;
 const arrow=act?"\u2190 ":"";const tail=act?"":" \u2192";
 B.copy.firstChild.data=arrow+"Copy"+tail;B.move.firstChild.data=arrow+"Move"+tail;
 B.copy.disabled=B.move.disabled=!c.length||run||!p.ready||!o.ready;B.del.disabled=!c.length||run;B.view.disabled=!file;B.edit.disabled=!file||PIC.test(c[0]?.name)&&!/\.svg$/i.test(c[0].name);B.ren.disabled=!one||run;B.dir.disabled=!p.ready;B.term.disabled=p.side!="phone"||!p.ready;
 $("froot").disabled=!linked||busy;$("froot").checked=root}
function setAct(i){if(act==i&&P[i].box.classList.contains("act"))return;act=i;P.forEach((p,n)=>p.box.classList.toggle("act",n==i));bar()}
const system=p=>p.where.root&&!/^\/(home|media|run\/media|tmp)\//.test(p.where.path+"/");
const warnRoot=()=>el("p","danger","Root access is on and this is a system folder. A wrong change here can stop the phone from starting.");
async function begin(op,p,names,dest,staged){if(busy||job&&job.running)return oops(Error("Wait for the job in progress to finish."));
 busy=true;bar();const rq={op,from:p.where||p,names,dest};
 try{let r=await api("start",rq);
  if(r.conflicts){const n=r.conflicts.length,how=await ask(n==1?"\u201c"+r.conflicts[0]+"\u201d is already there":n+" of these are already there",[...(n>1?[listOf(r.conflicts)]:[]),...(!p.all||p.all.some(e=>e.dir&&r.conflicts.includes(e.name))?["Folders are merged. This choice is for the files inside them too."]:[]),...(dest.root?["Replacing a file as root keeps its owner and permissions."]:[])],[[n==1?"Skip it":"Skip those","skip"],["Keep both","both"],["Replace","overwrite","main"]]);
   if(!how){if(staged)await api("unstage",{path:staged});return}
   r=await api("start",{...rq,conflict:how})}
  $("fjob").hidden=false;watch()}
 catch(e){if(staged)api("unstage",{path:staged}).catch(()=>{});oops(e)}
 finally{busy=false;bar()}}
async function transfer(op,p,dest,names){if(!names.length)return;
 if(dest.root&&!/^\/(home|media|run\/media|tmp)\//.test(dest.path+"/")||op=="move"&&system(p)){if(!await ask((op=="copy"?"Copy ":"Move ")+things(names.length)+"?",[warnRoot(),"To "+dest.path],[[op=="copy"?"Copy":"Move",true,"red"]]))return}
 begin(op,p,names,dest)}
const acts={
 copy:()=>transfer("copy",P[act],P[1-act].where,P[act].chosen.map(e=>e.name)),
 move:()=>transfer("move",P[act],P[1-act].where,P[act].chosen.map(e=>e.name)),
 async del(){const p=P[act],c=p.chosen;if(!c.length)return;const n=c.map(e=>e.name),d=c.filter(e=>e.dir&&!e.link).length;
  if(await ask("Delete "+things(n.length)+" from "+(p.side=="pc"?"this computer":"the phone")+"?",[listOf(n),(d?"Folders are deleted with everything in them. ":"")+"This cannot be undone. Nothing goes to a trash or recycle bin.",...(system(p)?[warnRoot()]:[])],[["Delete for good",true,"red"]]))begin("delete",p,n,p.where)},
 async ren(){const p=P[act],c=p.chosen;if(c.length!=1)return;const n=c[0].name,to=await ask("Rename",system(p)?[warnRoot()]:[],[["Rename",true,"main"]],n);if(!to||to==n)return;
  try{await api("rename",{...p.where,name:n,to});await both(p,to)}catch(e){oops(e)}},
 async dir(){const p=P[act];if(!p.ready)return;const n=await ask("New folder",system(p)?[warnRoot()]:[],[["Create",true,"main"]],"");if(!n)return;
  try{await api("mkdir",{...p.where,name:n});await both(p,n)}catch(e){oops(e)}},
 view(){const p=P[act],c=p.chosen;if(c.length==1&&!c[0].dir)open(p,c[0],false)},
 edit(){const p=P[act],c=p.chosen;if(c.length==1&&!c[0].dir)open(p,c[0],true)}};
acts.term=()=>{const p=P[act];termTab.at(root,p.path.phone)};
const both=(p,focus)=>Promise.all([p.load(focus),...P.filter(o=>o!=p&&o.side==p.side).map(o=>o.load())]);

// ---- progress ----
function watch(){clearTimeout(poll);poll=setTimeout(async()=>{
 try{job=await api("job")}catch(e){job=null;bar();$("fjob").className="bad";$("fjob").textContent=e.message;return}
 progress();bar();if(job.running)watch();else{P.forEach(p=>p.load())}},job&&job.running?300:60)}
function progress(){const b=$("fjob"),j=job,v={copy:["Copying","copied"],move:["Moving","moved"],delete:["Deleting","deleted"]}[j.op],l=el("div","line");b.replaceChildren(l);b.className="";
 if(j.running){l.append(el("b","",v[0]+" "+j.current),btn("Cancel",e=>{e.target.disabled=true;api("cancel").catch(()=>{})}));
  const g=el("progress");if(j.allFiles&&(j.allBytes||j.op=="delete")){g.max=j.allBytes||j.allFiles;g.value=j.allBytes?j.bytes:j.files}b.append(g,el("div","note",!j.allFiles?"Counting...":j.files+" of "+j.allFiles+(j.allBytes?", "+human(j.bytes)+" of "+human(j.allBytes):"")))}
 else{b.className=j.failed?"bad":j.canceled?"":"good";l.append(el("b","",(j.canceled?"Canceled. ":"Finished. ")+j.files+" "+v[1]+(j.skipped?", "+j.skipped+" skipped":"")+(j.failed?", "+j.failed+" failed":"")+"."+(j.canceled&&j.op!="delete"?" What was finished stays; the rest is untouched.":"")),btn("Close",()=>b.hidden=true))}
 if(j.errors.length||j.notes.length){const u=el("ul");for(const x of j.errors)u.append(el("li","e",x));for(const x of j.notes)u.append(el("li","w",x));b.append(u)}}

// ---- viewer and editor ----
async function open(p,e,edit){if(e.special)return;const w={...p.where,name:e.name};
 if(PIC.test(e.name)&&!edit){let u;try{const x=e.name.split(".").pop().toLowerCase();u=URL.createObjectURL(new Blob([await api("picture",w)],{type:TYPES[x]||"image/"+x}))}catch(x){return oops(x)}
  const d=el("dialog","fd big"),f=el("div","pic"),i=el("img");i.alt=e.name;i.src=u;const m=el("p","note",human(e.size));i.onload=()=>m.textContent=i.naturalWidth+" x "+i.naturalHeight+", "+human(e.size);i.onerror=()=>f.replaceChildren(el("p","","This picture could not be shown."));
  f.append(i);const b=el("div","btns");b.append(btn("Close",()=>d.close()));d.append(el("h3","",e.name),f,m,b);d.onclose=()=>{URL.revokeObjectURL(u);d.remove();p.rows.focus()};document.body.append(d);d.showModal();return}
 let r;try{r=await api("read",w)}catch(x){return oops(x)}
 const d=el("dialog","fd big"),t=el("textarea"),m=el("p","note"),b=el("div","btns");m.id="fdmsg";t.value=r.text;t.readOnly=true;t.spellcheck=false;t.setAttribute("aria-label",e.name);let was=t.value,saving=false;
 const dirty=()=>t.value!=was;
 const save=btn("Save",async()=>{if(saving||!dirty())return;if(system(p)&&!await ask("Save "+e.name+"?",[warnRoot()],[["Save",true,"red"]]))return;
  saving=true;save.disabled=true;const text=t.value;m.textContent="Saving...";
  try{r.stamp=(await api("write",{...w,text,stamp:r.stamp,crlf:r.crlf,bom:r.bom})).stamp;was=text;m.textContent="Saved.";p.load()}catch(x){m.textContent=x.message}
  saving=false;save.disabled=!dirty()},"main");save.disabled=true;save.hidden=true;
 const ed=btn("Edit",()=>{t.readOnly=false;ed.hidden=true;save.hidden=false;t.focus();t.setSelectionRange(0,0);m.textContent=w.root?"Editing as root.":"Editing."});
 if(r.mixed){ed.disabled=true;m.textContent="This file mixes two kinds of line endings, so it can be read but not edited here."}
 t.oninput=()=>save.disabled=saving||!dirty();
 const leave=async()=>{if(saving)return;if(!dirty()||await ask("Close without saving?",["Your changes to "+e.name+" will be lost."],[["Close without saving",true,"red"]]))d.close()};
 d.oncancel=x=>{if(x.target==d){x.preventDefault();leave()}};d.onclose=x=>{if(x.target==d){d.remove();p.rows.focus()}};
 d.onkeydown=x=>{if((x.ctrlKey||x.metaKey)&&x.key.toLowerCase()=="s"){x.preventDefault();if(!save.hidden)save.click()}};
 b.append(btn("Close",leave),ed,save);d.append(el("h3","",e.name+(w.root?" (root)":"")),t,m,b);document.body.append(d);d.showModal();if(edit&&!r.mixed)ed.click();else t.setSelectionRange(0,0)}

// ---- drag and drop ----
let held=null;
function dnd(p){let over=null;const clear=()=>{over&&over.classList.remove("over");over=null};
 p.rows.ondragstart=e=>{const r=e.target.closest(".row1");if(!r)return;const n=p.view[r.dataset.i].name;if(!p.sel.has(n)){p.sel=new Set([n]);p.cur=+r.dataset.i;p.mark()}
  held={p,where:p.where,names:p.chosen.map(x=>x.name)};e.dataTransfer.effectAllowed="copyMove";e.dataTransfer.setData("text/plain",held.names.join("\n"))};
 p.rows.ondragend=()=>held=null;
 const target=e=>{const r=e.target.closest(".row1"),x=r&&p.view[r.dataset.i];if(x&&x.dir&&!(held&&held.p==p&&held.names.includes(x.name)))return[r,x.name];return held&&held.p==p?null:[p.rows,""]};
 p.rows.ondragover=e=>{const t=p.ready&&(held||e.dataTransfer.types.includes("Files"))?target(e):null;e.preventDefault();e.stopPropagation();if(!t){clear();e.dataTransfer.dropEffect="none";return}
  e.dataTransfer.dropEffect=held&&e.shiftKey?"move":"copy";if(over!=t[0]){clear();over=t[0];over.classList.add("over")}};
 p.rows.ondragleave=e=>{if(!p.rows.contains(e.relatedTarget))clear()};
 p.rows.ondrop=async e=>{e.preventDefault();e.stopPropagation();const t=p.ready?target(e):null,h=held;clear();held=null;if(!t)return;
  const w=p.where;if(t[1])w.path=w.path.replace(/[\\/]$/,"")+(w.side=="pc"&&/^[A-Za-z]:|^\\\\/.test(w.path)?"\\":"/")+t[1];
  if(h){transfer(e.shiftKey?"move":"copy",h.p,w,h.names);return}
  // Entries must be taken now; the browser clears them once this returns.
  const roots=[...e.dataTransfer.items].map(i=>i.webkitGetAsEntry&&i.webkitGetAsEntry()).filter(Boolean);if(roots.length)fromDesktop(roots,w)}}
async function fromDesktop(roots,dest){if(busy||job&&job.running)return oops(Error("Wait for the job in progress to finish."));
 if(dest.root&&!/^\/(home|media|run\/media|tmp)\//.test(dest.path+"/")&&!await ask("Copy "+things(roots.length)+"?",[warnRoot(),"To "+dest.path],[["Copy",true,"red"]]))return;
 busy=true;bar();const b=$("fjob");b.hidden=false;b.className="";b.textContent="Reading the dropped files...";
 try{const fd=new FormData,add=async(e,at)=>{const path=at+e.name;
   if(e.isDirectory){fd.append(encodeURIComponent(JSON.stringify({path,dir:true})),"");const rd=e.createReader();for(;;){const l=await new Promise((y,n)=>rd.readEntries(y,n));if(!l.length)break;for(const x of l)await add(x,path+"/")}}
   else{const f=await new Promise((y,n)=>e.file(y,n));fd.append(encodeURIComponent(JSON.stringify({path,time:f.lastModified})),f,"f")}};
  for(const r of roots)await add(r,"");
  const s=await api("drop",fd);busy=false;b.hidden=true;await begin("copy",{side:"pc",path:s.path},roots.map(r=>r.name),dest,s.path)}
 catch(e){b.hidden=true;oops(e instanceof Error?e:Error("The dropped files could not be read."))}
 finally{busy=false;bar()}}

// ---- put it together ----
const P=[];P.push(new Pane(0,"pc"),new Pane(1,"phone"));$("panes").append(P[0].box,P[1].box);
for(const[id,k,t,key]of[["view","F3","View"],["edit","F4","Edit"],["copy","F5","Copy"],["move","F6","Move"],["ren","F2","Rename"],["dir","F7","New folder"],["del","F8","Delete"],["term","","Terminal here"]]){const b=B[id]=btn(t,()=>acts[id]());if(k)b.append(el("kbd","",k));$("fbtns").append(b)}
$("p_files").addEventListener("keydown",e=>{if((e.ctrlKey||e.metaKey)&&!e.shiftKey&&!e.altKey&&e.key.toLowerCase()=="h"&&!e.target.closest("dialog")){e.preventDefault();setHidden(!hidden);return}if(e.target.closest("dialog")||e.ctrlKey||e.altKey||e.metaKey)return;const id={F2:"ren",F3:"view",F4:"edit",F5:"copy",F6:"move",F7:"dir",F8:"del",Delete:"del"}[e.key];if(!id||e.key=="Delete"&&e.target.tagName=="INPUT")return;e.preventDefault();if(!B[id].disabled)acts[id]()});
function setHidden(v,keep=true){hidden=$("fhide").checked=v;if(keep)fetch("api/hidden",{method:"POST",headers:{"X-Token":token},body:JSON.stringify({on:v})}).catch(()=>{});P.forEach(p=>p.show())}
$("fhide").checked=hidden;$("fhide").onchange=()=>setHidden($("fhide").checked);
$("froot").onchange=async()=>{const c=$("froot"),want=c.checked;c.checked=root;
 if(want){if(!await ask("Turn on root access?",["This opens every folder on the phone, and lets you change and delete anything in it, including the system itself. It uses the developer password you connected with (devel-su).",el("p","danger","Deleting or changing the wrong file can leave the phone unable to start. It turns off again when you reconnect or close the app.")],[["Turn on root",true,"red"]]))return;
  busy=true;bar();try{await api("root");root=true}catch(e){oops(e)}busy=false}
 else root=false;
 bar();P.forEach(p=>p.side=="phone"&&p.load())};
let begun=false;
window.filesTab={hiddenFiles:v=>setHidden(!!v,false),shown(){document.body.classList.toggle("wide",true);if(!begun){begun=true;P.forEach(p=>p.start());setAct(0)}},hid(){document.body.classList.remove("wide")},
 connected(ok){root=false;if(!begun)return;for(const p of P)if(p.side=="phone"){if(ok)p.start();else{p.all=[];p.places.replaceChildren();p.show()}}bar()}};
setAct(0);P.forEach(p=>p.show());
})();
