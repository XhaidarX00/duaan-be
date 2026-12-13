package curhat

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed system_prompt.md
var baseSystemPrompt string

//go:embed knowledge.json
var rawKnowledgeJSON []byte

type KnowledgeChunk struct {
	Category  string         `json:"category"`
	Tags      []string       `json:"tags"`
	RiskLevel string         `json:"risk_level"`
	Title     string         `json:"title"`
	Content   string         `json:"content"`
	Metadata  map[string]any `json:"metadata"`
}

type ContextLoader struct {
	playbooksByTopic map[string][]KnowledgeChunk
	allPlaybooks     []KnowledgeChunk
	therapyTools     []KnowledgeChunk
	emotionReg       []KnowledgeChunk
	safetyProtocols  []KnowledgeChunk
	totalChunks      int
}

func NewContextLoader() (*ContextLoader, error) {
	var chunks []KnowledgeChunk
	if err := json.Unmarshal(rawKnowledgeJSON, &chunks); err != nil {
		return nil, fmt.Errorf("parse knowledge.json: %w", err)
	}

	cl := &ContextLoader{
		playbooksByTopic: make(map[string][]KnowledgeChunk),
		totalChunks:      len(chunks),
	}

	for _, c := range chunks {
		switch c.Category {
		case "case_playbooks":
			cl.allPlaybooks = append(cl.allPlaybooks, c)
			topic, _ := c.Metadata["topic"].(string)
			topic = NormalizeTopic(topic)
			cl.playbooksByTopic[topic] = append(cl.playbooksByTopic[topic], c)
		case "therapy_tools":
			cl.therapyTools = append(cl.therapyTools, c)
		case "emotion_regulation":
			cl.emotionReg = append(cl.emotionReg, c)
		case "safety_protocols":
			cl.safetyProtocols = append(cl.safetyProtocols, c)
		}
	}

	return cl, nil
}

// BuildSystemPrompt merakit prompt final per sesi sesuai topik pilihan Mini App.
func (cl *ContextLoader) BuildSystemPrompt(topicID, userName, userSummary string) string {
	topicID = NormalizeTopic(topicID)
	cfg := topicConfigs[topicID]

	var b strings.Builder

	// 1. Base system prompt non-direktif (dari system_prompt.md)
	b.WriteString(strings.TrimSpace(baseSystemPrompt))

	// 2. Arahan topik & sapaan awal (dari prompts.go)
	b.WriteString("\n\n---\n")
	b.WriteString(cfg.Directive)
	b.WriteString("\nSAPAAN AWAL: ")
	b.WriteString(cfg.OpeningHint)

	if name := strings.TrimSpace(userName); name != "" {
		b.WriteString("\nNama panggilan pengguna: ")
		b.WriteString(name)
		b.WriteByte('.')
	}

	// 3. Playbook kasus khusus topik terpilih (+ fallback umum "bebas")
	b.WriteString("\n\n---\n## PANDUAN KASUS RELEVAN\n")
	if topicID == "bebas" {
		writeChunks(&b, cl.allPlaybooks)
	} else {
		writeChunks(&b, cl.playbooksByTopic[topicID])
		writeChunks(&b, cl.playbooksByTopic["bebas"])
	}

	// 4. Kartu refleksi, regulasi emosi suara, & protokol krisis (WAJIB selalu masuk)
	b.WriteString("## KARTU REFLEKSI NON-DIREKTIF\n")
	writeChunks(&b, cl.therapyTools)

	b.WriteString("## PANDUAN REGULASI EMOSI SUARA\n")
	writeChunks(&b, cl.emotionReg)

	b.WriteString("## PROTOKOL KESELAMATAN & BATASAN WAJIB\n")
	writeChunks(&b, cl.safetyProtocols)

	// 5. Ringkasan memori sesi sebelumnya dari Redis (opsional)
	if s := strings.TrimSpace(userSummary); s != "" {
		b.WriteString("---\n## KONTEKS SESI SEBELUMNYA (gunakan natural, jangan sebut 'catatan')\n")
		b.WriteString(s)
		b.WriteByte('\n')
	}

	return b.String()
}

func writeChunks(b *strings.Builder, chunks []KnowledgeChunk) {
	for _, c := range chunks {
		b.WriteString("### ")
		b.WriteString(c.Title)
		b.WriteByte('\n')
		b.WriteString(c.Content)
		b.WriteString("\n\n")
	}
}
