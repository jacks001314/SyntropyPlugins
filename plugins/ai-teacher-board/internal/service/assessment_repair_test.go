package service

import (
	"encoding/json"
	"strings"
	"testing"
)

// repairFixtures are complete rewrites used by the test host when the plugin
// asks the model to repair placeholder reference answers. Real models answer
// this repair request with worked solutions; tests must not treat the repair
// call as an unexpected model turn.
var repairFixtures = map[string]map[string]any{
	"q-3": {
		"itemId":      "q-3",
		"answer":      "由 $Av=\\lambda v$ 得 $(A-\\lambda I)v=0$，令行列式 $|A-\\lambda I|=0$，即 $(2-\\lambda)(3-\\lambda)=0$，解得特征值 $\\lambda_1=2$，$\\lambda_2=3$。",
		"explanation": "特征值满足特征方程 $|A-\\lambda I|=0$。对矩阵 $A=\\begin{pmatrix}2&0\\\\0&3\\end{pmatrix}$ 计算得 $(2-\\lambda)(3-\\lambda)=0$，所以 $\\lambda_1=2$，$\\lambda_2=3$。",
		"rubric":      []string{"写出特征方程 $|A-\\lambda I|=0$（3 分）", "求出特征值 $\\lambda_1=2$，$\\lambda_2=3$（5 分）", "写出完整求解过程并下结论（2 分）"},
	},
}

// repairReplyFor returns the repair JSON for every item listed in the repair
// prompt, or "" if the prompt is not a repair request.
func repairReplyFor(params map[string]any) string {
	system, _ := params["system"].(string)
	if !strings.Contains(system, "参考答案教研员") {
		return ""
	}
	messages, _ := params["messages"].([]any)
	if len(messages) == 0 {
		return ""
	}
	prompt, _ := dshMap(messages[0])["content"].(string)
	start := strings.Index(prompt, "{")
	end := strings.LastIndex(prompt, "\n\n只返回 JSON")
	if start < 0 || end <= start {
		return ""
	}
	var body struct {
		Items []struct {
			ItemID string `json:"itemId"`
		} `json:"items"`
	}
	if json.Unmarshal([]byte(prompt[start:end+1]), &body) != nil {
		return ""
	}
	fixes := make([]map[string]any, 0, len(body.Items))
	for _, item := range body.Items {
		if fix, ok := repairFixtures[item.ItemID]; ok {
			fixes = append(fixes, fix)
		}
	}
	if len(fixes) == 0 {
		return ""
	}
	encoded, _ := json.Marshal(map[string]any{"fixes": fixes})
	return string(encoded)
}

func TestRepairReplyForIsRecognised(t *testing.T) {
	if repairReplyFor(map[string]any{"system": "x", "messages": []any{map[string]any{"content": "普通出题"}}}) != "" {
		t.Fatal("an ordinary authoring request must not be treated as a repair request")
	}
}
