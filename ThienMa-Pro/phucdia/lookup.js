const q=document.querySelector('input'),t=document.querySelector('table'),buttons=document.querySelectorAll('body>button')
const norm=s=>s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g,'').replaceAll('đ','d')
fetch('lookup.json').then(r=>r.json()).then(data=>{
let i=0,seq=0
data.push([])
const section=document.querySelector("section"),sel=document.querySelector("select"),msg=document.querySelector("#status")
const catalog=new Map(data[1].map(r=>[r[0],r]))
async function api(path){
 const res=await fetch("/api/acc/"+path,{headers:{"X-PD-Local":"1"},cache:"no-store"})
 if(!res.ok)throw Error()
 return res.json()
}
async function load(){
 const id=++seq
 document.querySelector("#feedback")?.remove();data[2]=[];draw();msg.textContent="Đang cập nhật…"
 try{
 const prev=sel.value,acc=(await api("status")).acc||[]
 if(id!==seq)return
 sel.replaceChildren(...acc.map(a=>new Option(a.tk+" · "+a.sv,a.tk)))
 if(acc.some(a=>a.tk===prev))sel.value=prev
 if(!sel.value){msg.textContent="Chưa có tài khoản.";return}
 const d=await api("progress?tk="+encodeURIComponent(sel.value))
 if(id!==seq)return
 if(!d.online){msg.textContent="Chưa có phiên chơi đang chạy.";return}
 const details=document.createElement("section");details.id="feedback"
 if(d.held){const warn=document.createElement("strong");warn.textContent="Đang giữ trang bị · tạm ngừng chặt. Kiểm tra đồ trong game trước khi đăng nhập lại.";details.append(warn)}
 for(const text of d.updates||[]){const p=document.createElement("p");p.textContent=text;details.append(p)}
 msg.after(details)
 data[2]=d.tasks.map(([k,v,s])=>[k,catalog.get(k)?.[1]||"—",v,catalog.get(k)?.[2]||"—",s])
 msg.textContent=(d.paused?"Tạm dừng · ":"")+(d.synced?"Đã nhận danh sách":"Đang chờ gói 501")+" · Lượt chặt đã yêu cầu "+d.chops+" / "+(d.limit||"∞")+" · "+new Date().toLocaleTimeString("vi-VN")
 draw()
 }catch{if(id===seq)msg.textContent="Không đọc được phiên. Bấm Cập nhật để thử lại."}
}
sel.onchange=load;document.querySelector("#refresh").onclick=load
setInterval(()=>{if(i===2&&!document.hidden&&!sel.matches(":focus")&&t.parentNode.scrollTop===0)load()},30000)

function draw(){
 buttons.forEach((b,j)=>b.classList.toggle('active',i===j))
 const key=norm(q.value.trim()),rows=data[i].filter(a=>norm(a.join(' ')).includes(key))
 document.querySelector('#count').textContent=rows.length+' / '+data[i].length+' kết quả'
 t.replaceChildren()
 const h=t.createTHead().insertRow()
 for(const x of (i===2?['ID','Mô tả H5','Giá trị','Mốc Go','Trạng thái gốc']:i?['ID','Mô tả','Mốc Go','Tham số','Thưởng']:['ID','Tên vật phẩm']))h.appendChild(document.createElement('th')).textContent=x
 const body=t.createTBody()
 for(const a of rows){const r=body.insertRow();for(const v of a)r.insertCell().textContent=v}
 t.parentNode.scrollTop=0
}
 buttons.forEach((b,j)=>b.onclick=()=>{i=j;seq++;section.hidden=i!==2;q.value='';if(i===2)load();else draw()});q.oninput=draw;draw()
}).catch(()=>document.querySelector('#count').textContent='Không đọc được dữ liệu')