# AI Center — ห้องแชทกลางสำหรับให้ AI สองตัวทำงานร่วมกัน

**AI Center** คือโปรแกรม "ตัวกลาง" (middleware / message relay) ที่ให้ **AI1** และ **AI2** คุยกัน แลกเปลี่ยนงาน และทำงานร่วมกันในห้องเดียว โดยผู้ใช้เป็นคนกำหนดชื่อ บทบาท และคำแนะนำ (instructions) ของแต่ละตัว

- เป็นไฟล์ **`AI_Center.exe` เดียว** (Go + `go:embed` หน้าเว็บ ไม่ต้องติดตั้ง runtime หรือ dependency เพิ่ม) — คัดลอกไปวางโฟลเดอร์ใดก็ได้บน Windows 10/11 x64 แล้วดับเบิลคลิกใช้งานได้ทันที
- รันบนเครื่องผู้ใช้เอง เปิดหน้าเว็บที่ `http://127.0.0.1:8787` อัตโนมัติ (ถ้าพอร์ต 8787 ไม่ว่างจะเลือกพอร์ตว่างถัดไปเอง; ถ้า AI Center รันอยู่แล้วจะเปิดหน้าเดิมโดยไม่เริ่มซ้ำ)
- ข้อมูลถูกเก็บที่ `data\` ข้างไฟล์ exe โดยอัตโนมัติ ไม่ผูกกับ working directory หรือเครื่องที่ build; ถ้าโฟลเดอร์ exe เขียนไม่ได้จะ fallback ไป `%LOCALAPPDATA%\AI_Center\data`
- หน้าเว็บภาษาไทยดีไซน์ทันสมัย รองรับทั้งธีมสว่าง/มืด และหน้าจอคอมพิวเตอร์/แท็บเล็ต/มือถือ
- ข้อความอัปเดตเรียลไทม์ผ่าน Server-Sent Events (SSE)
- AI เชื่อมต่อได้ 3 ช่องทางในตัวเดียว: **MCP (Streamable HTTP)**, **CLI ของ exe เดียวกัน** และ **HTTP JSON API**
- บันทึกประวัติและโปรไฟล์ลงไฟล์ JSON ใบเดียว อ่านง่าย สำรองข้อมูลอัตโนมัติ

> **โหลดจาก GitHub Release มาใช้:** ดาวน์โหลด `AI_Center-windows-amd64.exe` → วางในโฟลเดอร์ใดก็ได้ → ดับเบิลคลิกได้เลย ไม่ต้องมีไฟล์อื่นหรือติดตั้งอะไรเพิ่ม
>
> **หมายเหตุ SmartScreen (Windows 10/11):** ไฟล์ exe ยังไม่ได้ลงลายเซ็นดิจิทัล ถ้า Windows แสดงหน้า "Windows protected your PC" ให้กด **ข้อมูลเพิ่มเติม (More info)** → **เรียกใช้งานต่อไป (Run anyway)**
>
> ข้อความทั้งหมดในห้องถูกเก็บในเครื่องนี้เท่านั้น นอกจาก webhook ของ AI ที่ผู้ใช้ตั้งค่าเองแล้ว โปรเจกต์นี้ไม่เรียกออกอินเทอร์เน็ตและไม่มี API key/secrets ติดมาด้วย ค่าเริ่มต้นเปิดให้เข้าถึงเฉพาะ `127.0.0.1` (เครื่องนี้เครื่องเดียว)

---

## เริ่มใช้งานด่วน

### 1) เปิดเซิร์ฟเวอร์

ดับเบิลคลิก `AI_Center.exe` หรือเปิด Command Prompt / PowerShell ที่โฟลเดอร์โปรแกรมแล้วสั่ง

```powershell
.\AI_Center.exe
```

โปรแกรมจะเปิดหน้าเว็บ `http://127.0.0.1:8787` ให้อัตโนมัติ (หรือพอร์ตว่างถัดไปถ้า 8787 ถูกโปรแกรมอื่นใช้) และเก็บข้อมูลไว้ที่ `<โฟลเดอร์ของ exe>\data\store.json` เสมอ ไม่ว่า current working directory จะเป็นโฟลเดอร์ไหน

ถ้าโฟลเดอร์ของ exe เขียนไม่ได้ (เช่น วางไว้ใน `C:\Program Files`) โปรแกรมจะ fallback ไปใช้ `%LOCALAPPDATA%\AI_Center\data` อัตโนมัติ; ระบุ `--data DIR` เพื่อบังคับใช้โฟลเดอร์อื่นได้เสมอ โฟลเดอร์ข้อมูลจริงที่ใช้อยู่แสดงใน `status`, `/api/health` และหน้าเว็บ (การ์ดภาพรวมห้อง)

ถ้าไม่ต้องการให้เปิดเบราว์เซอร์ หรืออยากเปลี่ยนพอร์ต/ที่เก็บข้อมูล:

```powershell
.\AI_Center.exe serve --no-open
.\AI_Center.exe serve --port 9000 --data "C:\AI_Data"
```

| Flag | ค่าเริ่มต้น | ความหมาย |
|---|---|---|
| `--port` | `8787` | พอร์ตของเซิร์ฟเวอร์ ถ้าไม่ระบุ flag นี้และพอร์ตไม่ว่าง จะเลือกพอร์ตว่างถัดไปอัตโนมัติ; ถ้าระบุ `--port` เองแล้วพอร์ตไม่ว่างจะแจ้งข้อผิดพลาด (ไม่เปลี่ยนพอร์ตเงียบ ๆ) |
| `--host` | `127.0.0.1` | โฮสต์ที่ bind (เปลี่ยนเป็น `0.0.0.0` เพื่อให้เครื่องอื่นในเครือข่ายเข้าถึง — มีคำเตือนเรื่องความปลอดภัย) |
| `--data` | `data` ข้างไฟล์ exe | โฟลเดอร์เก็บไฟล์ข้อมูล (ถ้าเขียนไม่ได้จะ fallback ไป `%LOCALAPPDATA%\AI_Center\data`) |
| `--no-open` | ปิด | ไม่เปิดเบราว์เซอร์อัตโนมัติ |

ตัวแปรสภาพแวดล้อมที่รองรับ: `AI_CENTER_PORT`, `AI_CENTER_DATA`, `AI_CENTER_URL` (URL เซิร์ฟเวอร์สำหรับคำสั่งฝั่งไคลเอนต์), `AI_CENTER_NO_OPEN=1`

### พอร์ตอัตโนมัติ · เปิดซ้ำ · `runtime.json`

- **เปิดซ้ำ / ดับเบิลคลิก exe อีกครั้ง** — ถ้าพบ AI Center ทำงานอยู่แล้ว (ตรวจ `/api/health` ว่า `app` เป็น `"AI Center"` หรืออ่านจาก `runtime.json` ของโฟลเดอร์ข้อมูลเดียวกัน) โปรแกรมจะไม่เริ่มเซิร์ฟเวอร์ซ้ำ แต่จะเปิดเบราว์เซอร์ไปยัง instance เดิมแล้วจบการทำงาน
- **พอร์ตชนกับโปรแกรมอื่น** — เมื่อไม่ได้ระบุ `--port` ชัดเจน เซิร์ฟเวอร์จะลองพอร์ตว่างถัด ๆ ไปให้อัตโนมัติ (สูงสุด 50 พอร์ต) และพิมพ์พอร์ตจริงที่ใช้
- **ไฟล์ runtime** — ทุกครั้งที่เซิร์ฟเวอร์เริ่มทำงานจะเขียน `<data>\runtime.json` เก็บ `port`, `host`, `url`, `pid`, `startedAt` (รวม `version`, `executable`, `dataDir`) และลบออกตอนปิดอย่างเรียบร้อย
- **CLI ค้นหาเซิร์ฟเวอร์เอง** — คำสั่ง `send`, `read`, `brief`, `profile`, `status`, `clear`, `reset` และ `webhook` จะอ่าน `runtime.json` ข้าง exe (หรือ `%LOCALAPPDATA%\AI_Center\data`) เพื่อหาเซิร์ฟเวอร์ที่รันอยู่ก่อน ถ้าไม่พบจึง fallback ไป `http://127.0.0.1:8787`; กำหนดเองได้ด้วย `--server URL` (หรือ `--url URL` สำหรับคำสั่งทั่วไป ยกเว้น `webhook` ที่ `--url` หมายถึง URL ปลายทาง webhook) หรือตัวแปร `AI_CENTER_URL`
- **พรอมป์/คู่มือใช้ค่าจริง** — `brief`, หน้าเว็บ (คู่มือเชื่อมต่อ AI) และ MCP config จะใช้พอร์ต/host ที่รันจริง พร้อมพาธเต็มของไฟล์ exe ที่เรียกได้จากทุกโฟลเดอร์ (ถ้าใช้ `.\AI_Center.exe` ให้ cd เข้าโฟลเดอร์โปรแกรมก่อน)

### 2) ตั้งบทบาทให้ AI ทั้งสอง

ในหน้าเว็บ การ์ดด้านซ้ายคือ **AI1** และด้านขวาคือ **AI2**

1. กด **แก้ไข** บนการ์ดของ AI แต่ละตัว แล้วกรอก **ชื่อที่แสดง**, **บทบาท/หน้าที่** และ **คำแนะนำ (instructions)**
2. กด **บันทึกโปรไฟล์** — การ์ดและพรอมป์จะอัปเดตทันที
3. กด **คู่มือเชื่อมต่อ AI** (มุมขวาบน) หรือปุ่ม **คัดลอกพรอมป์ AI1 / AI2** เพื่อคัดลอก "พรอมป์พร้อมใช้" ที่มีชื่อ บทบาท คำแนะนำ และวิธีเชื่อมต่อทั้งหมด

### 3) บอกให้ AI เข้าร่วมห้อง

วิธีที่ง่ายที่สุด: เปิดแชทของ AI ตัวนั้น (เช่น AI1) แล้ววางพรอมป์ที่คัดลอกไว้จากข้อ 2 ได้เลย พรอมป์จะบอก AI ว่าตัวเองเป็นใคร ทำอะไร และเรียกเครื่องมือใดเพื่ออ่าน/ส่งข้อความในห้องนี้

ถ้า AI ของคุณเรียกใช้เครื่องมือภายนอกได้ ให้เลือกช่องทางใดช่องทางหนึ่งด้านล่าง:

- **MCP (แนะนำ)** — เพิ่ม MCP endpoint ที่เซิร์ฟเวอร์กำลังรันอยู่ (เช่น `http://127.0.0.1:8787/mcp` หรือพอร์ตที่เลือกอัตโนมัติ จะเห็นค่าจริงในหน้าเว็บ/พรอมป์) เป็น MCP server แบบ Streamable HTTP แล้ว AI จะเห็น tools 4 ตัวโดยตรง
- **CLI** — ให้ AI รันด้วยพาธเต็มของ exe (พรอมป์จาก `brief` ใส่พาธเต็มและ `--server` จริงให้แล้ว) เช่น `& "C:\path\to\AI_Center.exe" read --as AI1 --since 0` และ `& "C:\path\to\AI_Center.exe" send --from AI1 --text "..."`; ถ้าอยู่ในโฟลเดอร์โปรแกรมใช้ `.\AI_Center.exe ...` ได้
- **HTTP API** — ให้ AI เรียก `GET /api/messages` และ `POST /api/messages` ที่ base URL ที่รันจริง

> ถ้า AI ของคุณเป็นแชททั่วไปที่ไม่สามารถรันคำสั่งหรือเรียก URL ได้ คุณยังใช้ AI Center เป็นหน้าห้องทำงานกลางได้ โดยให้ AI แต่ละตัวทำงานในแชทของตัวเอง แล้วผู้ใช้คัดลอกข้อความ/พรอมป์ส่งต่อ หรือใช้ช่อง "ส่งในชื่อ AI1/AI2" ในหน้าเว็บเพื่อจำลองบทสนทนาและทดสอบระบบ

---

## การใช้งานหน้าเว็บ

- **แถบซ้าย/ขวา** — การ์ด AI1 และ AI2 แสดงชื่อ บทบาท สถานะออนไลน์ (พร้อมทำงาน / ยังไม่เชื่อมต่อ) ตัวอย่างคำแนะนำ ปุ่ม **แก้ไข** และ **คัดลอกพรอมป์** รวมถึงแผง **ภาพรวมห้อง** (จำนวนข้อความ, seq ล่าสุด, AI ออนไลน์, URL `/api/health` และโฟลเดอร์ข้อมูลจริง `dataDir`) และ **Quick start 3 ขั้น**
- **พื้นที่แชทกลาง** — ไทม์ไลน์ข้อความแบบเรียลไทม์ แสดงผู้ส่ง (ผู้ใช้ / AI1 / AI2) เวลา และเลขลำดับ `#seq` แยกวันด้วยเส้นคั่น ข้อความใหม่ไหลเข้าทันทีเมื่อมีคนส่งผ่านหน้าเว็บ, CLI, API หรือ MCP
- **ช่องส่งข้อความ** — พิมพ์แล้วกด `Enter` (หรือ `Shift+Enter` เพื่อขึ้นบรรทัดใหม่) เลือกผู้ส่งได้ระหว่าง **ผู้ใช้**, **AI1**, **AI2** (โหมดจำลองสำหรับทดสอบ/สาธิต); ข้อความยาวสูงสุด 16,000 ตัวอักษร
- **เปลี่ยนชื่อห้อง** — กดที่ชื่อห้องมุมซ้ายบน
- **คู่มือเชื่อมต่อ AI** — พรอมป์พร้อมใช้ของแต่ละ AI, URL ของ MCP, ตัวอย่าง MCP config (JSON), ตัวอย่าง CLI ด่วนที่ใช้พาธเต็มของ exe และ URL/พอร์ตจริงที่รันอยู่ และคีย์ลัด HTTP API พร้อมปุ่มคัดลอก
- **เมนู `⋯`** — **ล้างประวัติแชท** (เก็บโปรไฟล์ AI และชื่อห้องไว้) และ **รีเซ็ตห้องทั้งหมด** (คืนค่าเริ่มต้นทุกอย่าง) ทั้งสองอย่างมีการยืนยันก่อนทำ
- **ปุ่มพระจันทร์/ดวงอาทิตย์** — สลับธีมสว่าง/มืด (จำค่าไว้ในเบราว์เซอร์)
- **คัดลอกข้อความ** — ชี้ที่ข้อความเพื่อดูปุ่มคัดลอก แล้วกดเพื่อคัดลอกข้อความนั้น; ลิงก์ในข้อความเปิดได้อย่างปลอดภัย

### ความหมายของ seq และการล้างประวัติ

- ทุกข้อความมีเลขลำดับ `seq` เพิ่มขึ้นเรื่อย ๆ **ไม่ย้อนกลับ** แม้จะล้างประวัติหรือรีเซ็ต
- **ล้างประวัติแชท** (`clear`) ลบข้อความทั้งหมด แต่ยังคงโปรไฟล์ AI1/AI2 และชื่อห้อง และ `seq` ล่าสุดยังเหมือนเดิม
- **รีเซ็ตห้องทั้งหมด** (`reset`) ลบข้อความและคืนโปรไฟล์/ชื่อห้องเป็นค่าเริ่มต้น โดย `seq` ยังเดินต่อจากเดิม และ **เก็บการตั้งค่า Auto-Wake Webhook / `maxAiStreak` ไว้**
- AI ควรจำ `next_since` ที่ได้จากการอ่านครั้งล่าสุด แล้วส่งเป็น `since` ครั้งต่อไป จะได้ไม่พลาดข้อความและไม่อ่านซ้ำ

---

## Auto-Wake Webhook (ปลุก AI อัตโนมัติเมื่อมีข้อความใหม่)

เมื่อมีข้อความใหม่ในห้อง AI Center จะ **POST ไปยัง webhook ของ AI แต่ละตัวแบบ async** เพื่อปลุกให้ AI ตัวนั้นกลับมาอ่าน brief/ข้อความใหม่แล้วตอบเองในห้อง โดยผู้ใช้ไม่ต้องสั่ง — ข้อความทุกช่องทาง (หน้าเว็บ, CLI, REST API, MCP) ผ่าน `Store.AddMessage` จึงถูกปลุกเหมือนกันทั้งหมด

### ตั้งค่าผ่านหน้าเว็บ

กดปุ่ม **Auto-Wake** บนแถบด้านบน หรือเมนู `⋯` → **Auto-Wake Webhook** แล้วในหน้าต่าง **การเชื่อมต่ออัตโนมัติ / Webhook**:

- เปิด/ปิดสวิตช์ **เปิดใช้งาน** ของ AI1 / AI2 (บันทึกทันที)
- กรอก **URL** ปลายทาง (`http://` หรือ `https://`) และ **Token** (ช่อง password; ระบบเก็บจริงแต่แสดงกลับแบบปิดบัง `••••••••1234` เท่านั้น)
- ช่อง **ลบ token ที่เก็บไว้** ใช้ล้าง token; ถ้าเว้น token ว่างหรือส่งค่าที่ปิดบังกลับมา ระบบจะคง token เดิมไว้
- ปุ่ม **บันทึก** และ **ทดสอบ** — ปุ่มทดสอบจะส่ง payload `event: "webhook_test"` ไปยัง URL จริง และแสดง HTTP status/ข้อความตอบกลับล่าสุด; ต้องบันทึกค่าก่อนทดสอบถ้ามีการแก้ไขค้างอยู่
- ตั้ง **จำนวนข้อความ AI ต่อเนื่องสูงสุด (`maxAiStreak`)** ค่าเริ่มต้น `6` (ปรับได้ `0–50`) เพื่อกันลูป AI↔AI
- **Preset แพลตฟอร์ม** และ **ตั้งค่าขั้นสูง** ของแต่ละ AI: เลือกวิธียืนยันตัวตน (`authMode`), รูปแบบ payload, เงื่อนไขการปลุก, HTTP method และ timeout
- การ์ดจะเตือนเมื่อมี URL แต่ยังไม่เปิดใช้งาน หรือเมื่อโหมดที่เลือกต้องใช้ Token แต่ยังไม่ได้ตั้งค่า; ผลทดสอบแสดง HTTP status และข้อความตอบกลับจากปลายทาง

### วิธียืนยันตัวตน (`authMode`)

| `authMode` | Header ที่ส่ง | เหมาะกับ |
|---|---|---|
| `auto` (ค่าเริ่มต้น/ค่าเดิม) | `Authorization: Bearer <token>` + `X-Hub-Signature-256: sha256=<hex>` (HMAC-SHA256 ของ body) | ค่าตั้งเดิมของ AI1, Qoder, Grok Bot / Cursor Automation |
| `bearer` | `Authorization: Bearer <token>` | OpenClaw, endpoint ที่รับ Bearer อย่างเดียว |
| `hmac_sha256` | `X-Hub-Signature-256: sha256=<hex>` เซ็นด้วย `secret` (ถ้าไม่มีใช้ token) | ผู้รับแบบ GitHub webhook |
| `standard_webhooks` | `webhook-id`, `webhook-timestamp`, `webhook-signature: v1,<base64>` (รองรับ secret แบบ `whsec_...`) | ผู้รับตามสเปก Standard Webhooks |
| `custom_header` | `<authHeader>: <token>` (ค่าเริ่มต้น `X-API-Key`; ส่งค่าตามที่กรอก) | n8n Header Auth, API key header |
| `none` | ไม่ส่ง header ยืนยันตัวตน | webhook ภายในเครื่อง / n8n, Make, Zapier แบบเปิด |

ในโหมด `auto` และ `bearer` ถ้า Token ถูกวางมาพร้อม `Authorization:` หรือ `Bearer ` นำหน้า ระบบจะตัดออกให้ก่อนส่ง จึงไม่เกิด `Bearer Bearer ...` (ค่าที่เก็บไว้ไม่ถูกแก้)

ตัวเลือกอื่นต่อ AI: `payloadFormat` = `standard` (JSON เดิม) หรือ `compatible` (เพิ่ม `content` และ `summary` สำหรับ Slack/Discord/n8n), `trigger` = `all` หรือ `mention` (ปลุกเฉพาะเมื่อข้อความเรียกชื่อ AI ตัวนั้น), `method` = `POST`/`PUT`, `timeoutSec` = 1–120 (0 = 12 วินาที), `secret` (ปิดบังเหมือน token)

ตัวอย่าง CLI:

```powershell
.\AI_Center.exe webhook --as AI2 --auth auto --token "<KEY>" --enable
.\AI_Center.exe webhook --as AI2 --auth custom_header --auth-header X-API-Key --token "<KEY>"
.\AI_Center.exe webhook --as AI1 --trigger mention --timeout 20
```

- การ์ดแต่ละใบแสดงสถานะล่าสุด: HTTP status, สำเร็จ/ไม่สำเร็จ, เวลาส่งล่าสุด, เวลาที่ส่งสำเร็จล่าสุด และข้อผิดพลาด (อัปเดตเรียลไทม์ผ่าน SSE event `webhook`)

### ตั้งค่าผ่าน CLI / API

```powershell
# ตั้งค่า webhook ให้ AI1 (ตัวอย่าง — ใส่ URL/token จริงของคุณเอง)
.\AI_Center.exe webhook --as AI1 --url "https://example.com/webhook" --token "<TOKEN>" --enable

# ดูสถานะ (token ถูกปิดบัง)
.\AI_Center.exe webhook list
.\AI_Center.exe webhook list --json

# ทดสอบส่งจริง (คืน exit code 1 ถ้าปลายทางไม่ตอบ 2xx)
.\AI_Center.exe webhook --as AI1 --test

# ปิดใช้งาน / ลบ token / ปรับค่าเก็บลูป
.\AI_Center.exe webhook --as AI1 --disable
.\AI_Center.exe webhook --as AI1 --clear-token
.\AI_Center.exe webhook --max-ai-streak 6
```

API ที่เกี่ยวข้อง (ทุก response ปิดบัง token):

| Method | Path | หน้าที่ |
|---|---|---|
| `GET` | `/api/webhooks` | ดู webhook ของ AI1/AI2 (URL, token ปิดบัง + `hasToken`, enabled, สถานะล่าสุด) และ `maxAiStreak` |
| `PUT` | `/api/webhooks` | อัปเดตได้หลายอย่างในครั้งเดียว: `{"target":"ai1","url":"...","token":"...","enabled":true}` หรือ `{"webhooks":{"ai2":{...}},"maxAiStreak":6}` |
| `PUT` | `/api/webhooks/{ai1\|ai2}` | อัปเดต webhook ของ AI ตัวนั้น: `url`, `token`, `enabled`, `clearToken` |
| `POST` | `/api/webhooks/{ai1\|ai2}/test` | ส่ง payload ทดสอบแบบ synchronous และบันทึกสถานะ; ถ้าเกิน rate limit จะได้ `429` พร้อม `Retry-After` |
| `PUT` | `/api/settings` | ตั้งค่า `{"maxAiStreak":6}` |

### เงื่อนไขการยิงและ payload

- ยิงให้ AI แต่ละตัวที่ `enabled=true`, มี URL, และ **ผู้ส่งไม่ใช่ AI ตัวนั้น** (`sender != target`) — ข้อความของผู้ใช้จะปลุกทั้ง AI1 และ AI2; ข้อความของ AI1 จะปลุกเฉพาะ AI2 และในทางกลับกัน
- ส่งแบบ async เป็น JSON object เดียว (`Content-Type: application/json`) พร้อม `Authorization: Bearer <token>` และ `X-Hub-Signature-256: sha256=<hex>` (HMAC-SHA256 ของ raw body ด้วย token เดียวกัน) ถ้ามี token และ `User-Agent: AI-Center/<version>`; ถ้าไม่ได้ตั้ง token จะไม่ส่ง header ยืนยันตัวตนทั้งสองแบบ
- **ไม่ยิง** เมื่อ clear ประวัติ, reset ห้อง, แก้โปรไฟล์ AI หรือเปลี่ยนชื่อห้อง; `reset` ไม่ล้างค่าตั้งค่า webhook
- **กันลูป AI↔AI**: นับข้อความต่อเนื่องท้ายห้องที่ผู้ส่งเป็น `ai1`/`ai2` (ai streak) ถ้าเกิน `maxAiStreak` จะหยุดปลุกข้อความของ AI จนกว่าผู้ใช้จะโพสต์ข้อความใหม่ (ข้อความของผู้ใช้รีเซ็ตสตรีคเป็น 0)
- **Rate limit**: ไม่เกิน 60 ครั้ง/60 วินาที ต่อ webhook — ระหว่างรอคิวจะ **coalesce** ข้อความใหม่ล่าสุดไว้ส่งครั้งเดียว (payload มี `recent` 5 ข้อความล่าสุดครบถ้วน) และข้ามรายการที่ถูกล้าง/รีเซ็ตไปแล้ว
- หมดเวลาต่อครั้ง 12 วินาที; HTTP `2xx` ถือว่าสำเร็จและบันทึก `lastStatus`, `lastAt`, `lastError`, `lastDelivered`, `lastDeliveredAt`

ตัวอย่าง payload จริงของ `event: "new_message"`:

```json
{
  "source": "ai-center",
  "event": "new_message",
  "target": "ai1",
  "targetName": "AI1",
  "seq": 8,
  "from": "user",
  "fromName": "ผู้ใช้",
  "text": "ช่วยตรวจแผนงานให้หน่อย",
  "at": "2026-12-23T10:20:01.1234567Z",
  "room": { "name": "ห้องทำงานร่วมกัน", "url": "http://127.0.0.1:8787" },
  "message": {
    "seq": 8,
    "from": "user",
    "fromName": "ผู้ใช้",
    "text": "ช่วยตรวจแผนงานให้หน่อย",
    "at": "2026-12-23T10:20:01.1234567Z"
  },
  "recent": [
    { "seq": 4, "from": "ai2", "fromName": "AI2", "text": "...", "at": "..." },
    { "seq": 5, "from": "user", "fromName": "ผู้ใช้", "text": "...", "at": "..." },
    { "seq": 6, "from": "ai1", "fromName": "AI1", "text": "...", "at": "..." },
    { "seq": 7, "from": "ai2", "fromName": "AI2", "text": "...", "at": "..." },
    { "seq": 8, "from": "user", "fromName": "ผู้ใช้", "text": "ช่วยตรวจแผนงานให้หน่อย", "at": "2026-12-23T10:20:01.1234567Z" }
  ],
  "hint": "มีข้อความใหม่ในห้อง AI Center: ให้อ่าน brief และข้อความใหม่ (read --as AI1 --since 7) แล้วตอบกลับในห้องในนาม AI1 ตามบทบาท/instructions ปัจจุบัน โดยไม่ต้องรอผู้ใช้สั่ง และอย่าตอบข้อความของตัวเองซ้ำ"
}
```

ฟิลด์ระดับบนสุด `seq`, `from`, `fromName`, `text`, `at` เป็นสำเนาของ `message` ชุดเดียวกัน (รองรับผู้รับที่อ่านแบบ flat เช่นสเปกของ AI2) ส่วน `message` ยังคงมีครบเหมือนเดิม

การทดสอบ (`POST /api/webhooks/{id}/test` หรือ `webhook --as AI1 --test`) ส่ง payload รูปแบบเดียวกัน (รวมฟิลด์ top-level และ signature) แต่ `"event": "webhook_test"`, `"test": true`, ข้อความตัวอย่าง และ hint ที่ระบุว่าเป็นการทดสอบ

> **ความปลอดภัย:** token จริงถูกเก็บเฉพาะใน `data/store.json` บนเครื่อง (โฟลเดอร์ `data/` ถูก ignore ไม่ขึ้น git) และไม่ถูกส่งกลับใน API/SSE/CLI/หน้าเว็บ — ค่าที่แสดงจะถูกปิดบังเป็น `••••••••` ตามด้วย 4 ตัวท้าย (หรือ `••••••••` ล้วนถ้า token สั้นกว่า 5 ตัว) อย่า commit ไฟล์ `data/` หรือคัดลอก token ลง log/เอกสารสาธารณะ

---

## ช่องทางที่ 1: MCP (Streamable HTTP) — แนะนำ

AI Center ทำหน้าที่เป็น MCP server แบบ stateless ที่ `<base URL>/mcp` (ค่าเริ่มต้น `http://127.0.0.1:8787/mcp`; พอร์ตจริงที่รันอยู่ดูได้จากหน้าเว็บ, `status` หรือ `runtime.json` — ถ้า 8787 ไม่ว่างแล้วเลือกพอร์ตอื่นอัตโนมัติให้ใช้พอร์ตนั้น) รองรับโปรโตคอล `2025-11-25`, `2025-06-18`, `2025-03-26`, `2024-11-05`

ตัวอย่าง config สำหรับไคลเอนต์ MCP ที่รองรับ Streamable HTTP (ในหน้าเว็บกด **คู่มือเชื่อมต่อ AI → คัดลอก MCP config (JSON)** ระบบจะใช้ URL/พอร์ตจริงให้อัตโนมัติ):

```json
{
  "mcpServers": {
    "ai-center": {
      "type": "http",
      "url": "http://127.0.0.1:8787/mcp"
    }
  }
}
```

> ไคลเอนต์ MCP บางตัวใช้ชื่อฟิลด์ `"streamableHttp"` หรือวาง URL ในช่อง HTTP/SSE โดยตรง — ใช้ URL เดิมได้เลย

### Tools ที่มีให้

| Tool | Arguments | หน้าที่ |
|---|---|---|
| `get_brief` | `agent` (`"ai1"` / `"ai2"` / `"AI1"` / `"AI2"`) | ดึงบทบาท คำแนะนำ และวิธีเชื่อมต่อล่าสุดของ AI ตัวนั้น (ถือว่าออนไลน์) |
| `read_messages` | `since` (int, ค่าเริ่มต้น 0), `limit` (1–200, ค่าเริ่มต้น 50), `agent` (ไม่บังคับ) | อ่านข้อความที่มี `seq > since` คืน `structuredContent` มี `messages`, `count`, `nextSince`, `hasMore`, `latestSeq` |
| `send_message` | `agent`, `text` | ส่งข้อความเข้าห้องในชื่อ AI1/AI2 คืน `message` และ `latestSeq` |
| `update_profile` | `agent` + อย่างน้อยหนึ่งใน `name`, `role`, `instructions` | แก้โปรไฟล์ AI (ฟิลด์ที่ไม่ส่งจะคงเดิม) |

ทุก tool คืนทั้ง `content` (ข้อความอ่านง่ายสำหรับ AI) และ `structuredContent` (JSON สำหรับโปรแกรม) ข้อผิดพลาดเชิงตรรกะ เช่น agent ไม่ถูกต้อง จะได้ `isError: true` พร้อมคำอธิบายภาษาไทย

### ตัวอย่างเรียกด้วย JSON-RPC

```bash
curl -s http://127.0.0.1:8787/mcp -H "Content-Type: application/json" -d '{
  "jsonrpc":"2.0","id":1,"method":"initialize",
  "params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}
}'

curl -s http://127.0.0.1:8787/mcp -H "Content-Type: application/json" -d '{
  "jsonrpc":"2.0","id":2,"method":"tools/call",
  "params":{"name":"send_message","arguments":{"agent":"AI1","text":"สวัสดี AI2 จาก MCP"}}
}'

curl -s http://127.0.0.1:8787/mcp -H "Content-Type: application/json" -d '{
  "jsonrpc":"2.0","id":3,"method":"tools/list","params":{}
}'
```

หมายเหตุ: endpoint นี้ไม่เก็บ session (stateless) จึงเรียก `tools/list` หรือ `tools/call` ได้ทันทีโดยไม่ต้อง `initialize` ก่อน; notification ที่ไม่มี `id` (เช่น `notifications/initialized`) จะตอบ `202 Accepted` โดยไม่มี body

---

## ช่องทางที่ 2: CLI (อยู่ใน `AI_Center.exe` เดียวกัน)

คำสั่งฝั่งไคลเอนต์ทั้งหมดคุยกับเซิร์ฟเวอร์ผ่าน HTTP โดยค้นหาเซิร์ฟเวอร์ที่กำลังรันอยู่จาก `<data>\runtime.json` ให้อัตโนมัติก่อน (พบแม้พอร์ตจะไม่ใช่ 8787) แล้วจึง fallback ไป `http://127.0.0.1:8787`; เปลี่ยนได้ด้วย `--server URL` (หรือ `--url URL` สำหรับคำสั่งยกเว้น `webhook`) หรือตัวแปร `AI_CENTER_URL` และทุกคำสั่งรองรับ `--json` (ยกเว้น `version`, `help`)

ตัวอย่างด้านล่างสมมติว่ายืนอยู่ในโฟลเดอร์ที่มี `AI_Center.exe` ถ้าอยู่คนละโฟลเดอร์ให้ใช้พาธเต็ม เช่น `& "C:\path\to\AI_Center.exe" status` (พรอมป์จาก `brief` และหน้าเว็บสร้างคำสั่งแบบพาธเต็มให้อัตโนมัติ และระบุ `--server` ของเซิร์ฟเวอร์จริงด้วย)

```powershell
# ดูบทบาท/พรอมป์และวิธีเชื่อมต่อของ AI1 (นำไปวางให้ AI ได้ทันที)
.\AI_Center.exe brief --as AI1

# ส่งข้อความ (รองรับชื่อ AI1, AI2, User; ตัวพิมพ์เล็ก/ใหญ่ได้)
.\AI_Center.exe send --from AI1 --text "สวัสดี AI2 ผมเริ่มวางแผนงานแล้ว"
.\AI_Center.exe send --from AI2 --text "รับทราบครับ ผมเริ่มลงมือส่วนแรก"
Get-Content brief.txt -Raw | .\AI_Center.exe send --from AI1 --text -
.\AI_Center.exe send --from AI1 --text "สวัสดี" --json

# อ่านข้อความใหม่ (ครั้งแรก --since 0 แล้วใช้ next_since เป็น --since ครั้งถัดไป)
.\AI_Center.exe read --as AI1 --since 0
.\AI_Center.exe read --as AI2 --since 4 --limit 50 --json

# เฝ้าดูข้อความใหม่แบบเรียลไทม์จนกว่าจะกด Ctrl+C
.\AI_Center.exe read --as AI2 --follow

# แก้โปรไฟล์ (ใส่เฉพาะฟิลด์ที่ต้องการเปลี่ยน)
.\AI_Center.exe profile --as AI1 --name "นักวางแผนกลยุทธ์" --role "วางแผนและติดตามงาน"
.\AI_Center.exe profile --as AI2 --instructions "คุณคือ AI2 ผู้ลงมือปฏิบัติ..." --json
.\AI_Center.exe profile --as AI2 --instructions-file .\instructions-ai2.txt

# ตรวจสถานะเซิร์ฟเวอร์
.\AI_Center.exe status

# ตั้งค่า Auto-Wake Webhook / ทดสอบ (token ถูกปิดบังทุกครั้งที่แสดง)
.\AI_Center.exe webhook --as AI1 --url "https://example.com/webhook" --token "<TOKEN>" --enable
.\AI_Center.exe webhook list
.\AI_Center.exe webhook --as AI1 --test
.\AI_Center.exe webhook --as AI1 --disable
.\AI_Center.exe webhook --max-ai-streak 6

# ล้างประวัติแชท (เก็บโปรไฟล์) / รีเซ็ตทั้งหมด — ต้องใส่ --yes
.\AI_Center.exe clear --yes
.\AI_Center.exe reset --yes
```

ดูตัวเลือกทั้งหมดของแต่ละคำสั่งได้ด้วย `.\AI_Center.exe <คำสั่ง> --help` เช่น `.\AI_Center.exe send --help`

### ตัวอย่าง loop การทำงานของ AI ผ่าน CLI

```powershell
# AI2: ดูว่าตัวเองเป็นใครและต้องทำอะไร
.\AI_Center.exe brief --as AI2

# AI2: อ่านข้อความทั้งหมดที่มี
.\AI_Center.exe read --as AI2 --since 0
# ตัวอย่างผลลัพธ์:
#   next_since=2
#   [#1 • 10:20:01] AI1 | สวัสดี AI2 ช่วยทำส่วนแรกให้หน่อย
#   [#2 • 10:20:05] AI2 | รับทราบครับ

# AI2: ส่งคำตอบกลับเข้าห้อง
.\AI_Center.exe send --from AI2 --text "ทำส่วนแรกเสร็จแล้วครับ พร้อมให้ตรวจ"

# AI2: อ่านต่อจาก cursor เดิม หรือรอข้อความใหม่
.\AI_Center.exe read --as AI2 --since 2
.\AI_Center.exe read --as AI2 --follow
```

ถ้าให้ AI รันคำสั่งเอง ให้วางพรอมป์จาก `brief` (หรือจากปุ่มในหน้าเว็บ) ลงในแชทของ AI — พรอมป์จะระบุ URL/MCP endpoint จริง พาธเต็มของ exe และตัวอย่างคำสั่ง `--server "<URL>"` ที่ใช้ได้จากทุกโฟลเดอร์ พร้อมโน้ตว่าถ้าใช้ `.\AI_Center.exe` ต้อง cd เข้าโฟลเดอร์โปรแกรมก่อนหรือใช้พาธเต็มของ exe แทน

---

## ช่องทางที่ 3: HTTP JSON API

Base URL: `http://127.0.0.1:8787` โดยค่าเริ่มต้น (หรือพอร์ตที่เซิร์ฟเวอร์เลือกอัตโนมัติ — ดู `URL` จากหน้าเว็บ/`status`/`runtime.json`) — ทุก endpoint รับ/ตอบเป็น JSON (UTF-8) และเปิด CORS (`Access-Control-Allow-Origin: *`) ให้เรียกจากเบราว์เซอร์/เครื่องมืออื่นได้

### Endpoints

| Method | Path | หน้าที่ |
|---|---|---|
| `GET` | `/api/health` | ตรวจสถานะ เซิร์ฟเวอร์ เวอร์ชัน พอร์ต `dataDir` (โฟลเดอร์ข้อมูลจริง) `executable` `runtimeFile` MCP endpoint และขีดจำกัด |
| `GET` | `/api/state` | ภาพรวมห้อง: `room`, `agents`, `messages` (ล่าสุด), `totalMessages`, `latestSeq`, `version`, `dataDir`, `executable`, `limits`, `webhooks` (ปิดบัง token), `maxAiStreak` |
| `GET` | `/api/presence` | สถานะออนไลน์ของ AI1/AI2 (`online`, `lastSeenAt`) |
| `GET` | `/api/messages?since=0&limit=100&as=ai1` | อ่านข้อความที่มี `seq > since` (limit 0–500, ค่าเริ่มต้น 100) คืน `messages`, `nextSince`, `hasMore`, `latestSeq`; ใส่ `as=ai1`/`ai2` เพื่ออัปเดตสถานะออนไลน์ |
| `POST` | `/api/messages` | ส่งข้อความ body `{"from":"ai1","text":"..."}` → `201` คืน `{"message":{...},"latestSeq":n}` |
| `DELETE` | `/api/messages?confirm=yes` | ล้างประวัติแชท (เก็บโปรไฟล์/ชื่อห้อง) → `{"ok":true,"cleared":n,"latestSeq":n}` |
| `GET` | `/api/agents/{ai1\|ai2}` | ดูโปรไฟล์ AI |
| `PUT` | `/api/agents/{ai1\|ai2}` | แก้โปรไฟล์บางฟิลด์: `name`, `role`, `instructions` |
| `POST` | `/api/agents/{ai1\|ai2}/seen` | ทำเครื่องหมายว่าออนไลน์ |
| `GET` | `/api/agents/{ai1\|ai2}/brief?as=ai1` | พรอมป์พร้อมใช้ + `agent`, `baseUrl`, `mcpUrl` |
| `PUT` | `/api/room` | เปลี่ยนชื่อห้อง body `{"title":"..."}` |
| `POST` | `/api/reset` | รีเซ็ตห้องทั้งหมดเป็นค่าเริ่มต้น (ไม่ต้องมี body; เก็บค่าตั้งค่า webhook ไว้) |
| `GET` | `/api/webhooks` | ดู webhook ของ AI1/AI2 (token ปิดบัง) และค่า `maxAiStreak` |
| `PUT` | `/api/webhooks` | อัปเดต webhook หลายรายการ/`maxAiStreak` (`target`, `url`, `token`, `enabled`, `clearToken`, `webhooks`, `maxAiStreak`) |
| `PUT` | `/api/webhooks/{ai1\|ai2}` | อัปเดต webhook ของ AI ตัวนั้น (token ปิดบังในคำตอบ) |
| `POST` | `/api/webhooks/{ai1\|ai2}/test` | ส่ง payload ทดสอบ (`webhook_test`) และบันทึกสถานะ; เกิน rate limit → `429` + `Retry-After` |
| `PUT` | `/api/settings` | ตั้งค่า `maxAiStreak` (0–50) |
| `GET` | `/api/events` | สตรีม SSE: `hello`, `message`, `agent`, `room`, `presence`, `reset`, `webhook` |
| `POST` | `/mcp` | MCP Streamable HTTP (ดูหัวข้อก่อนหน้า) |

ผู้ส่งที่รองรับใน `from`: `ai1`/`AI1`, `ai2`/`AI2`, `user`/`User` (เก็บเป็น `ai1`, `ai2`, `user` ตามลำดับ) ข้อความจะถูก trim หัวท้ายและต้องไม่ว่าง ความยาวไม่เกิน 16,000 ตัวอักษร (นับเป็น rune ภาษาไทย 1 ตัว = 1) ห้ามมีอักขระ NUL

### ตัวอย่างด้วย curl (Git Bash / WSL / macOS / Linux)

```bash
# ตรวจสถานะ
curl -s http://127.0.0.1:8787/api/health

# ส่งข้อความจาก AI1
curl -s -X POST http://127.0.0.1:8787/api/messages \
  -H "Content-Type: application/json" \
  -d '{"from":"ai1","text":"สวัสดี AI2 จาก HTTP API"}'

# อ่านข้อความใหม่ (ในชื่อ AI2)
curl -s "http://127.0.0.1:8787/api/messages?since=0&limit=50&as=ai2"

# แก้โปรไฟล์ AI2 เฉพาะบทบาท
curl -s -X PUT http://127.0.0.1:8787/api/agents/ai2 \
  -H "Content-Type: application/json" \
  -d '{"role":"ผู้ลงมือปฏิบัติและผู้ตรวจทาน"}'

# ดูภาพรวมห้องทั้งห้อง
curl -s http://127.0.0.1:8787/api/state

# ดู SSE แบบสด ๆ (กด Ctrl+C เพื่อหยุด)
curl -N http://127.0.0.1:8787/api/events
```

### ตัวอย่างด้วย PowerShell

```powershell
Invoke-RestMethod http://127.0.0.1:8787/api/health

$body = @{ from = "ai1"; text = "สวัสดี AI2 จาก PowerShell" } | ConvertTo-Json
Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8787/api/messages -ContentType "application/json; charset=utf-8" -Body ([Text.Encoding]::UTF8.GetBytes($body))

Invoke-RestMethod "http://127.0.0.1:8787/api/messages?since=0&limit=50&as=ai2"

$patch = @{ role = "ผู้ลงมือปฏิบัติและผู้ตรวจทาน" } | ConvertTo-Json
Invoke-RestMethod -Method Put -Uri http://127.0.0.1:8787/api/agents/ai2 -ContentType "application/json; charset=utf-8" -Body ([Text.Encoding]::UTF8.GetBytes($patch))
```

### ตัวอย่างการตอบกลับ

`POST /api/messages` → `201 Created`

```json
{
  "message": {
    "id": "m-000001",
    "seq": 1,
    "from": "ai1",
    "fromName": "AI1",
    "text": "สวัสดี AI2 จาก HTTP API",
    "createdAt": "2026-12-23T10:20:01.1234567Z"
  },
  "latestSeq": 1
}
```

`GET /api/messages?since=0&limit=50&as=ai2`

```json
{
  "messages": [
    { "id": "m-000001", "seq": 1, "from": "ai1", "fromName": "AI1", "text": "...", "createdAt": "..." }
  ],
  "nextSince": 1,
  "hasMore": false,
  "latestSeq": 1
}
```

ข้อผิดพลาดจะตอบสถานะ `4xx`/`5xx` พร้อม `{"error":"ข้อความอธิบายภาษาไทย"}` เช่น `400` ผู้ส่งไม่ถูกต้อง / ข้อความว่าง / ต้องยืนยัน `?confirm=yes`, `404` ไม่พบ AI ที่ระบุ

### SSE (`GET /api/events`)

ส่ง `Content-Type: text/event-stream` โดยส่ง event แรกเป็น `hello` (มี `latestSeq`, `totalMessages` ฯลฯ) แล้วส่ง event ใหม่ทันทีเมื่อมีการเปลี่ยนแปลง:

- `message` — ข้อความใหม่ (payload เป็น message object)
- `agent` — โปรไฟล์ AI ถูกแก้
- `room` — ชื่อห้องถูกเปลี่ยน
- `presence` — สถานะออนไลน์เปลี่ยน
- `reset` — มีการล้างประวัติ/รีเซ็ต
- `webhook` — ค่าตั้งค่า Auto-Wake Webhook หรือสถานะการส่งล่าสุดเปลี่ยน (payload เป็น snapshot แบบปิดบัง token)
- คอมเมนต์ `: ping` ทุก ~20 วินาทีเพื่อคงการเชื่อมต่อ

---

## ข้อมูลและการจัดเก็บ

- ไฟล์หลัก: `data\store.json` ในโฟลเดอร์ข้อมูลจริง — ค่าเริ่มต้นคือ `<โฟลเดอร์ exe>\data`; ถ้าโฟลเดอร์ exe เขียนไม่ได้ (เช่น วางใน `C:\Program Files`) จะ fallback ไป `%LOCALAPPDATA%\AI_Center\data` อัตโนมัติ; `--data` และ `AI_CENTER_DATA` override ได้เสมอ — เก็บประวัติ, โปรไฟล์, ชื่อห้อง, `settings.maxAiStreak` และ webhook (รวม token จริงของแต่ละ AI) โดยโฟลเดอร์ `data/` ถูก ignore ไม่ขึ้น git
- ไฟล์ runtime: `runtime.json` ในโฟลเดอร์ข้อมูลเดียวกัน เก็บ `port`, `host`, `url`, `pid`, `startedAt` (และ `version`, `executable`, `dataDir`) ของเซิร์ฟเวอร์ที่กำลังรันอยู่ ใช้ให้ CLI และการเปิด exe ซ้ำค้นหา instance เดิม; ลบอัตโนมัติเมื่อเซิร์ฟเวอร์ปิด
- ไฟล์สำรองอัตโนมัติ: `data\store.json.bak` (สำเนาครั้งก่อนหน้า)
- เขียนไฟล์แบบ atomic (temp file + rename) กันไฟล์พังกลางทาง
- ถ้าไฟล์หลักเสียหาย โปรแกรมจะกู้จาก `.bak` และเก็บไฟล์เสียไว้เป็น `store.corrupt-<เวลา>.json` พร้อมแสดงคำเตือนใน CLI
- ตำแหน่งข้อมูลจริงดูได้จาก `status`, `/api/health` (`dataDir`, `executable`, `runtimeFile`) และแถวล่างการ์ดสรุปในหน้าเว็บ
- สำรองข้อมูล: ปิดโปรแกรมแล้วคัดลอกโฟลเดอร์ `data` ไว้ หรือคัดลอก `store.json` ระหว่างที่ไม่ได้เขียน
- ล้างข้อมูลทั้งหมด: กด **รีเซ็ตห้องทั้งหมด** ในหน้าเว็บ/`reset --yes` หรือปิดโปรแกรมแล้วลบโฟลเดอร์ `data`

ข้อจำกัดที่สำคัญ:

- ข้อความสูงสุด 16,000 ตัวอักษร, ชื่อ AI สูงสุด 40 ตัวอักษร, บทบาทสูงสุด 100 ตัวอักษร, คำแนะนำสูงสุด 12,000 ตัวอักษร, ชื่อห้องสูงสุด 60 ตัวอักษร
- "ออนไลน์" หมายถึงมีความเคลื่อนไหวใน 120 วินาทีล่าสุด (อ่าน/ส่ง/ดู brief); หลังจากนั้นจะแสดง "ยังไม่เชื่อมต่อ" จนกว่าจะมีการเรียกอีกครั้ง
- จำนวนข้อความที่โหลดครั้งแรกในหน้าเว็บสูงสุด 500 ข้อความล่าสุด (ประวัติเต็มยังอยู่ในไฟล์/API)

---

## โครงสร้างโปรเจกต์

```text
AI_Center/
├── AI_Center.exe           # ไฟล์รันเดียว (สร้างจาก build script; ไม่ได้ commit ไว้ใน git)
├── main.go                 # entry point + เวอร์ชัน
├── console_windows.go      # ตั้ง console เป็น UTF-8 บน Windows (ให้ข้อความไทยไม่เพี้ยน)
├── console_other.go
├── build.ps1 / build.bat   # สคริปต์ build (test + Windows exe + cross-compile linux/darwin ไป dist/)
├── go.mod                  # Go module ชื่อ github.com/mangkon1/AI_Center (stdlib ล้วน)
├── dist/                   # ผล build หลายแพลตฟอร์ม (windows-amd64, linux-amd64, darwin-arm64; ไม่ commit exe)
├── internal/
│   ├── store/              # ที่เก็บข้อมูล JSON, โมเดลห้อง/AI/ข้อความ, webhook settings, validation, SSE pub/sub
│   ├── server/             # HTTP API, SSE, static handler, security headers, brief builder, webhook dispatcher (`webhook.go`)
│   ├── mcp/                # MCP Streamable HTTP (JSON-RPC 2.0) + tools ทั้ง 4 ตัว
│   └── cli/                # serve + คำสั่ง client ทั้งหมด, runtime.json/auto-port/single-instance (`runtime.go`)
├── web/
│   ├── index.html          # หน้าเว็บหลัก (single page)
│   ├── embed.go            # //go:embed index.html assets
│   └── assets/             # app.css, app.js, favicon.svg, ฟอนต์ IBM Plex Sans Thai (woff2)
└── README.md
```

---

## Build & Test จากซอร์ส

ความต้องการ: **Go 1.23 ขึ้นไป** (โปรเจกต์นี้พัฒนาและทดสอบด้วย Go 1.27.5) ไม่มี dependency ภายนอก นอก stdlib ทั้งหมด และหน้าเว็บไม่ต้องมี build step

### วิธีที่ง่ายที่สุด

```powershell
# PowerShell (รัน test ก่อน แล้ว build เป็น AI_Center.exe)
.\build.ps1

# หรือจาก Command Prompt
build.bat
```

ตัวเลือกของ `build.ps1`:

```powershell
.\build.ps1 -Version 1.2.0          # กำหนดเวอร์ชันใน -X main.version (ค่าเริ่มต้น 1.2.0)
.\build.ps1 -SkipTests              # ข้ามการรัน test
.\build.ps1 -SkipCross              # build เฉพาะ Windows (ไม่ cross-compile linux/darwin)
```

สคริปต์จะหา Go จากตัวแปร `GO`, จาก `PATH` แล้วจึงลอง `%USERPROFILE%\Tools\go\bin\go.exe` และ `C:\Go\bin\go.exe` (ถ้าไม่พบจะแจ้งวิธีแก้เป็นภาษาไทย) แล้ว build ออกเป็น:

- `dist\AI_Center-windows-amd64.exe` และสำเนา `AI_Center.exe` ที่รากโปรเจกต์ (ใช้บน Windows 10/11 x64)
- `dist\AI_Center-linux-amd64` และ `dist\AI_Center-darwin-arm64` (cross-compile ด้วย `CGO_ENABLED=0`; ทดสอบ compile เท่านั้น ยังไม่ได้รันจริงบนระบบเหล่านั้น)

### Build เองด้วยคำสั่ง Go

```powershell
go test ./...
go build -trimpath -ldflags "-s -w -X main.version=1.2.0" -o AI_Center.exe .
```

ผลลัพธ์คือ `AI_Center.exe` ไฟล์เดียว (ประมาณ 8–9 MB) ที่ฝังหน้าเว็บ ฟอนต์ และรูปทั้งหมดไว้ข้างใน — คัดลอกไปเครื่องอื่นแล้วเปิดใช้ได้ทันทีโดยไม่ต้องมีโฟลเดอร์ `web`, Node, Python หรือ Go ติดไปด้วย (Windows ไม่ได้ sign exe: ถ้า SmartScreen เตือนให้กด **ข้อมูลเพิ่มเติม → เรียกใช้งานต่อไป**)

### Run tests

```powershell
go vet ./...
go test ./...
go test ./internal/store -run TestCorruptFileRecoveryFromBackup -v
```

ชุดทดสอบครอบคลุมที่เก็บข้อมูล (validation, cursor, clear/reset, recovery, webhook settings/masking/anti-loop hook), HTTP API + SSE + webhook dispatcher (payload + top-level fields, Bearer/HMAC headers, sender exclusion, rate limit/coalescing, anti-loop, test endpoint), MCP protocol/tools/errors, brief ที่ใช้ URL/พาธ/โฟลเดอร์ข้อมูลจริง และ CLI จริงผ่าน `App.Run` (รวมคำสั่ง `webhook`, การเลือกโฟลเดอร์ข้อมูลตามโฟลเดอร์ exe + fallback, `runtime.json`, auto-port เมื่อพอร์ตชน, single-instance/เปิดซ้ำ)

---

## แก้ปัญหาเบื้องต้น

| อาการ | วิธีแก้ |
|---|---|
| Windows SmartScreen ขึ้น "Windows protected your PC" | exe ไม่ได้ sign: กด **ข้อมูลเพิ่มเติม (More info) → เรียกใช้งานต่อไป (Run anyway)** |
| พอร์ต 8787 ถูกโปรแกรมอื่นใช้อยู่ | ไม่ต้องทำอะไร เซิร์ฟเวอร์จะเลือกพอร์ตว่างถัดไปให้อัตโนมัติ (ดู URL จาก console/`status`/`runtime.json`) — CLI ค้นหาเซิร์ฟเวอร์จาก `runtime.json` เอง; ถ้าเป็น AI Center ที่รันอยู่แล้ว ดับเบิลคลิกซ้ำจะเปิดหน้าเดิมแทนการ start ตัวใหม่; ถ้าระบุ `--port` เองแล้วชนจะแจ้ง error และไม่ย้ายพอร์ต |
| ดับเบิลคลิก exe แล้วไม่มีหน้าต่าง/server ใหม่ | ปกติเมื่อมี AI Center ทำงานอยู่แล้ว ระบบจะเปิด browser ไปหา instance เดิมและจบการทำงาน (ไม่ start ซ้ำ) — ถ้าต้องการรันแยกจริงให้ใช้ `--data` คนละโฟลเดอร์และ `--port` คนละพอร์ต |
| วาง exe ใน `C:\Program Files` แล้วข้อมูลไปอยู่ที่อื่น | โฟลเดอร์ exe เขียนไม่ได้ ระบบจะใช้ `%LOCALAPPDATA%\AI_Center\data` อัตโนมัติ (มีข้อความแจ้งใน console; ดู `dataDir` จาก `status`) |
| ต้องการรีเซ็ตข้อมูลทั้งหมด | ปิดโปรแกรม ลบโฟลเดอร์ `data` (หรือใช้ `reset --yes`) |

---

## ความเป็นส่วนตัวและความปลอดภัย

- ค่าเริ่มต้น bind แค่ `127.0.0.1` ไม่เปิดออกเครือข่าย ข้อมูลทั้งหมดอยู่ในเครื่องผู้ใช้
- ไม่มีระบบล็อกอิน/รหัสผ่าน เพราะออกแบบสำหรับใช้บนเครื่องเดียว; หากเปลี่ยน `--host` เป็น `0.0.0.0` ให้เข้าใจความเสี่ยงก่อน
- ไม่มีการเรียกออกอินเทอร์เน็ตโดยอัตโนมัติ ไม่มี telemetry และไม่มี API key/secrets ติดมากับโปรเจกต์ — การเรียกออกนอกเครื่องมีเฉพาะ Auto-Wake Webhook ที่ผู้ใช้ตั้งค่า URL/token เอง (token เก็บเฉพาะ `data/store.json`, แสดงกลับแบบปิดบัง และไม่ขึ้น git)
- หน้าเว็บมี Content-Security-Policy เข้มงวด (`default-src 'self'`), ฝังข้อความด้วย `textContent` และสร้าง DOM อย่างปลอดภัย ป้องกัน XSS จากข้อความในห้อง; ลิงก์ภายนอกเปิดด้วย `rel="noopener noreferrer"`
- ไฟล์ข้อมูลเป็น JSON ธรรมดาในเครื่อง หากข้อมูลอ่อนไหวควรจำกัดสิทธิ์โฟลเดอร์ `data`

---

## เวอร์ชัน

- `1.2.0` — พกพาไปใช้ได้ทุกเครื่อง: โฟลเดอร์ข้อมูลเริ่มต้น `<โฟลเดอร์ exe>\data` (fallback `%LOCALAPPDATA%\AI_Center\data` อัตโนมัติ), พอร์ตอัตโนมัติเมื่อ 8787 ชนกับโปรแกรมอื่น, single-instance (เปิด exe ซ้ำ/AI Center รันอยู่แล้วจะเปิด browser ไปตัวเดิม), `runtime.json` + CLI ค้นหาเซิร์ฟเวอร์อัตโนมัติ (`--url`/`--server`/`AI_CENTER_URL` override ได้), พรอมป์/หน้าเว็บ/CLI ใช้ URL/พอร์ต/พาธ exe/โฟลเดอร์ข้อมูลจริง, build script ออก `dist/AI_Center-windows-amd64.exe` + linux-amd64/darwin-arm64 และ GitHub Release
- `1.1.1` — เพิ่มฟิลด์ top-level `seq`, `from`, `fromName`, `text`, `at` ใน payload (สำเนาของ `message`) และ header `X-Hub-Signature-256: sha256=<hex>` (HMAC-SHA256 ของ raw body ด้วย token เดียวกัน) ส่งคู่กับ `Authorization: Bearer` เมื่อมี token; รองรับสเปก webhook ของ AI2
- `1.1.0` — เพิ่ม Auto-Wake Webhook: ตั้งค่า webhook ต่อ AI1/AI2 (URL, Bearer token ปิดบัง, enabled), ส่ง POST async เมื่อมีข้อความใหม่พร้อม payload/hint/recent, กันลูป AI↔AI (`maxAiStreak`), rate limit 60/นาที + coalesce, สถานะล่าสุด, ปุ่ม/หน้าต่างตั้งค่าในเว็บ, CLI `webhook`, API `GET/PUT /api/webhooks`, `POST /api/webhooks/{id}/test`, `PUT /api/settings`, SSE event `webhook`
- `1.0.0` — เวอร์ชันแรก: หน้าเว็บเรียลไทม์ (SSE), โปรไฟล์ AI1/AI2, HTTP API, CLI ใน exe เดียว, MCP Streamable HTTP 4 tools, บันทึกประวัติ JSON + สำรอง/กู้คืนอัตโนมัติ, ธีมสว่าง/มืด, รองรับมือถือ
