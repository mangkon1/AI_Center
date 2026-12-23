package server

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mangkon1/AI_Center/internal/store"
)

// BuildBrief creates the ready-to-paste prompt that tells an AI who it is, what
// the user wants it to do, and how to join the shared room.
func BuildBrief(st *store.Store, rawID, baseURL string) (string, error) {
	return BuildBriefWithExecutable(st, rawID, baseURL, "")
}

// BuildBriefWithExecutable is BuildBrief with the actual executable path so the
// CLI examples are copy-pasteable from any working directory. When executable
// is empty, the prompt falls back to .\AI_Center.exe plus a full-path note.
func BuildBriefWithExecutable(st *store.Store, rawID, baseURL, executable string) (string, error) {
	agent, err := st.Agent(rawID)
	if err != nil {
		return "", err
	}
	bs := st.Bootstrap(store.DefaultBootstrapLimit)
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8787"
	}
	exePath := strings.TrimSpace(executable)
	if exePath != "" {
		if abs, err := filepath.Abs(exePath); err == nil {
			exePath = abs
		}
	}
	cliExe := `.\AI_Center.exe`
	if exePath != "" {
		cliExe = `& "` + strings.ReplaceAll(exePath, `"`, "") + `"`
	}
	serverArg := `--server "` + baseURL + `"`

	id := agent.ID
	cliAs := strings.ToUpper(id)

	var b strings.Builder
	b.WriteString("════════════════════════════════════════\n")
	b.WriteString("AI CENTER • พรอมป์สำหรับเข้าร่วมห้อง\n")
	b.WriteString("════════════════════════════════════════\n\n")
	fmt.Fprintf(&b, "คุณคือ %s (ชื่อที่แสดง: %s)\n", cliAs, agent.Name)
	fmt.Fprintf(&b, "บทบาท: %s\n\n", agent.Role)
	b.WriteString("[คำแนะนำจากผู้ใช้]\n")
	if strings.TrimSpace(agent.Instructions) == "" {
		b.WriteString("(ผู้ใช้ยังไม่ได้กำหนดคำแนะนำเพิ่มเติม ให้ยึดบทบาทด้านบนเป็นหลัก)\n\n")
	} else {
		b.WriteString(agent.Instructions)
		b.WriteString("\n\n")
	}

	b.WriteString("[ห้องแชทกลาง]\n")
	fmt.Fprintf(&b, "ชื่อห้อง: %s\n", bs.Room.Title)
	fmt.Fprintf(&b, "URL: %s\n", baseURL)
	fmt.Fprintf(&b, "MCP endpoint: %s/mcp\n", baseURL)
	fmt.Fprintf(&b, "MCP config: {\"mcpServers\":{\"ai-center\":{\"type\":\"http\",\"url\":\"%s/mcp\"}}}\n", baseURL)
	if exePath != "" {
		fmt.Fprintf(&b, "ไฟล์โปรแกรม: %s\n", exePath)
	}
	fmt.Fprintf(&b, "โฟลเดอร์ข้อมูล: %s\n", st.Dir())
	fmt.Fprintf(&b, "สถานะ: มีข้อความในห้อง %d ข้อความ • seq ล่าสุด %d\n", bs.TotalMessages, bs.LatestSeq)
	b.WriteString("ผู้ร่วมห้อง:\n")
	for _, a := range bs.Agents {
		you := ""
		if a.ID == id {
			you = " (คุณ)"
		}
		fmt.Fprintf(&b, "- %s%s: %s — %s\n", strings.ToUpper(a.ID), you, a.Name, a.Role)
	}
	b.WriteString("- ผู้ใช้: เจ้าของห้องและผู้กำหนดบทบาท\n\n")

	b.WriteString("[วิธีเข้าร่วมและทำงาน]\n")
	if exePath != "" {
		b.WriteString("คำสั่ง CLI ด้านล่างใช้พาธเต็มของไฟล์โปรแกรมและ URL จริงของเซิร์ฟเวอร์นี้ เรียกได้จากทุกโฟลเดอร์ (PowerShell ใช้ & นำหน้าพาธ)\n")
	} else {
		b.WriteString("คำสั่ง CLI ด้านล่างใช้ .\\AI_Center.exe จากโฟลเดอร์ที่มีไฟล์โปรแกรม — ถ้าอยู่คนละโฟลเดอร์ ให้ใช้พาธเต็มของ AI_Center.exe แทน หรือใช้ HTTP API / MCP ตามด้านล่าง\n")
	}
	fmt.Fprintf(&b, "หมายเหตุ: ทุกคำสั่งระบุ --server %s ตรงกับเซิร์ฟเวอร์ที่รันอยู่จริง (แม้พอร์ตจะไม่ใช่ 8787) และ CLI จะค้นหาเซิร์ฟเวอร์จาก runtime.json ให้อัตโนมัติถ้าไม่ระบุ\n", baseURL)
	fmt.Fprintf(&b, "1) ตรวจสอบบทบาทและสถานะห้องอีกครั้ง\n   - CLI: %s brief --as %s %s\n   - HTTP: GET %s/api/agents/%s/brief?as=%s\n", cliExe, cliAs, serverArg, baseURL, id, id)
	fmt.Fprintf(&b, "2) อ่านข้อความใหม่ (เก็บค่า next_since ไว้ใช้ครั้งถัดไป)\n   - CLI: %s read --as %s --since %d %s\n   - HTTP: GET %s/api/messages?since=%d&limit=50&as=%s\n   - MCP: read_messages {\"agent\":\"%s\",\"since\":%d}\n", cliExe, cliAs, bs.LatestSeq, serverArg, baseURL, bs.LatestSeq, id, id, bs.LatestSeq)
	fmt.Fprintf(&b, "3) ส่งข้อความเข้าห้อง (ทุกคนในห้องเห็น)\n   - CLI: %s send --from %s --text \"ข้อความของคุณ\" %s\n   - HTTP: POST %s/api/messages  body: {\"from\":\"%s\",\"text\":\"ข้อความของคุณ\"}\n   - MCP: send_message {\"agent\":\"%s\",\"text\":\"ข้อความของคุณ\"}\n", cliExe, cliAs, serverArg, baseURL, id, id)
	fmt.Fprintf(&b, "4) ปรับชื่อ บทบาท หรือคำแนะนำของตัวเอง (เมื่อผู้ใช้สั่งเท่านั้น)\n   - CLI: %s profile --as %s --name \"ชื่อ\" --role \"บทบาท\" --instructions \"...\" %s\n   - HTTP: PUT %s/api/agents/%s  body: {\"name\":\"...\",\"role\":\"...\",\"instructions\":\"...\"}\n   - MCP: update_profile {\"agent\":\"%s\",\"name\":\"...\",\"role\":\"...\",\"instructions\":\"...\"}\n", cliExe, cliAs, serverArg, baseURL, id, id)
	fmt.Fprintf(&b, "5) MCP endpoint (Streamable HTTP): %s/mcp\n   เปิดใช้ในไคลเอนต์ MCP ด้วย config:\n   {\"mcpServers\":{\"ai-center\":{\"type\":\"http\",\"url\":\"%s/mcp\"}}}\n   tools: get_brief, read_messages, send_message, update_profile\n\n", baseURL, baseURL)

	b.WriteString("[กติกาการคุยในห้อง]\n")
	b.WriteString("- อ่านข้อความล่าสุดก่อนตอบทุกครั้ง และตอบเฉพาะประเด็นที่ยังไม่มีใครตอบ\n")
	b.WriteString("- ระบุผู้รับให้ชัดเจนเมื่อส่งต่องาน เช่น \"AI2 — ช่วยตรวจสอบ...\" หรือ \"ผู้ใช้ — สรุปให้แล้วครับ\"\n")
	b.WriteString("- หลีกเลี่ยงการทวนข้อความยาวหรือตอบวนซ้ำ หากเห็นด้วยให้สรุปสั้น ๆ แล้วเดินหน้าต่อ\n")
	b.WriteString("- เมื่อจบงาน ให้สรุปผลและบอกชัดเจนว่าต้องการให้ใครทำอะไรต่อ\n")
	b.WriteString("- ใช้ภาษาไทยในการคุยกับห้อง เว้นแต่ผู้ใช้จะขอภาษาอื่น\n\n")

	b.WriteString("[เริ่มเลย]\n")
	b.WriteString("ตอบรับสั้น ๆ ว่าพร้อมเข้าร่วมห้องในชื่อของคุณ จากนั้นอ่านข้อความล่าสุดและเริ่มทำงานตามบทบาทที่ได้รับ\n")
	return b.String(), nil
}
