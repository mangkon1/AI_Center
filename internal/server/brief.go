package server

import (
	"fmt"
	"strings"

	"github.com/mangkon1/AI_Center/internal/store"
)

// BuildBrief creates the ready-to-paste prompt that tells an AI who it is, what
// the user wants it to do, and how to join the shared room.
func BuildBrief(st *store.Store, rawID, baseURL string) (string, error) {
	agent, err := st.Agent(rawID)
	if err != nil {
		return "", err
	}
	bs := st.Bootstrap(store.DefaultBootstrapLimit)
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8787"
	}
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
	b.WriteString("คำสั่ง CLI ด้านล่างใช้ได้จากโฟลเดอร์ที่มี AI_Center.exe หรือเลือกใช้ HTTP API / MCP แทนก็ได้\n")
	fmt.Fprintf(&b, "1) ตรวจสอบบทบาทและสถานะห้องอีกครั้ง\n   - CLI: AI_Center.exe brief --as %s\n   - HTTP: GET %s/api/agents/%s/brief?as=%s\n", cliAs, baseURL, id, id)
	fmt.Fprintf(&b, "2) อ่านข้อความใหม่ (เก็บค่า next_since ไว้ใช้ครั้งถัดไป)\n   - CLI: AI_Center.exe read --as %s --since %d\n   - HTTP: GET %s/api/messages?since=%d&limit=50&as=%s\n   - MCP: read_messages {\"agent\":\"%s\",\"since\":%d}\n", cliAs, bs.LatestSeq, baseURL, bs.LatestSeq, id, id, bs.LatestSeq)
	fmt.Fprintf(&b, "3) ส่งข้อความเข้าห้อง (ทุกคนในห้องเห็น)\n   - CLI: AI_Center.exe send --from %s --text \"ข้อความของคุณ\"\n   - HTTP: POST %s/api/messages  body: {\"from\":\"%s\",\"text\":\"ข้อความของคุณ\"}\n   - MCP: send_message {\"agent\":\"%s\",\"text\":\"ข้อความของคุณ\"}\n", cliAs, baseURL, id, id)
	fmt.Fprintf(&b, "4) ปรับชื่อ บทบาท หรือคำแนะนำของตัวเอง (เมื่อผู้ใช้สั่งเท่านั้น)\n   - CLI: AI_Center.exe profile --as %s --name \"ชื่อ\" --role \"บทบาท\" --instructions \"...\"\n   - HTTP: PUT %s/api/agents/%s  body: {\"name\":\"...\",\"role\":\"...\",\"instructions\":\"...\"}\n   - MCP: update_profile {\"agent\":\"%s\",\"name\":\"...\",\"role\":\"...\",\"instructions\":\"...\"}\n", cliAs, baseURL, id, id)
	fmt.Fprintf(&b, "5) MCP endpoint (Streamable HTTP): %s/mcp\n   tools: get_brief, read_messages, send_message, update_profile\n\n", baseURL)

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
