package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ai_teacher_board/internal/exam"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

// The shapes below are copied from the real no-tool run of this plugin on a
// 29-page teacher-edition PDF: the answer page itself prints "作图略" /
// "证明见解析", and the model copied that into answer/rubric while writing a
// full explanation. Those items must be reported for repair.
func TestInspectAssessmentPlaceholdersFindsWhatRealRunsProduced(t *testing.T) {
	items := []exam.AssessmentItem{
		{ID: "q-21", Number: 21, Kind: "work", Points: 8, Prompt: "因式分解", Answer: "（1）原式 $=xy(x^2-y^2)=xy(x+y)(x-y)$；<br>（2）原式 $=-2b(a^2-8a+16)=-2b(a-4)^2$。", Explanation: "（1）先提公因式 $xy$，再用平方差公式：$x^3y-xy^3=xy(x^2-y^2)=xy(x+y)(x-y)$。（2）先提公因式 $-2b$，再用完全平方公式。", Rubric: []string{"每小题4分：提公因式正确、公式运用正确并得到最终结果。"}},
		{ID: "q-22", Number: 22, Kind: "work", Points: 7, Prompt: "画对称三角形", Answer: "（1）作图略，$B'(-2,2)$，$C'(1,4)$；<br>（2）作点 $B$ 关于 $x$ 轴的对称点，连接该对称点与点 $C$，与 $x$ 轴的交点即为点 $P$，作图略。", Explanation: "关于 $y$ 轴对称时横坐标变为相反数，故 $B'(-2,2)$，$C'(1,4)$。要求 $PB+PC$ 最小，作 $B$ 关于 $x$ 轴的对称点 $B''$，连接 $B''C$，与 $x$ 轴的交点即为点 $P$。", Rubric: []string{"（1）正确画出对称三角形并写出 $B',C'$ 坐标；（2）正确作出对称点及交点 $P$，保留作图痕迹。"}},
		{ID: "q-23", Number: 23, Kind: "work", Points: 8, Prompt: "尺规作图与证明", Answer: "（1）作图见解析；<br>（2）线段垂直平分线上的点到线段两端的距离相等；角平分线上的点到角两边的距离相等。", Explanation: "（1）分别作角平分线和线段 $MN$ 的垂直平分线，交点记为 $P$。（2）利用垂直平分线性质得 $MP=NP$，利用角平分线性质得 $PC=PD$，由 HL 证得 $Rt\\triangle PCM\\cong Rt\\triangle PDN$，从而 $MC=ND$。", Rubric: []string{"（1）尺规作图正确并保留痕迹；（2）两个依据填写正确，后续用 HL 证明全等并得出结论。"}},
		{ID: "q-26", Number: 26, Kind: "work", Points: 9, Prompt: "探究题", Answer: "（1）（i）证明见解析；（ii）点 $F$ 运动的路径长为 $4$；<br>（2）$CG$ 的最小值为 $3$。", Explanation: "（1）（i）由 $DE\\perp AB$、$FG\\perp BC$ 得 $\\angle PED=\\angle DGF=90^\\circ$，结合等边三角形条件证明 $\\triangle PED\\cong\\triangle DGF$（AAS），从而 $DE=FG$。", Rubric: []string{"（1）（i）全等证明正确；（ii）构造辅助图形并说明轨迹，求出路径长4；（2）构造旋转辅助线，确定点 $G$ 的轨迹，求得最小值3。"}},
		{ID: "q-25", Number: 25, Kind: "work", Points: 6, Prompt: "拼图与完全平方公式", Answer: "（1）$(a+b+c)^2=a^2+b^2+c^2+2ab+2ac+2bc$；<br>（2）$18$；<br>（3）拼图见解析，拼成一边长为 $2a+b$、另一边长为 $3a+2b$ 的长方形。", Explanation: "（1）大正方形边长为 $a+b+c$，分割后面积为 $a^2+b^2+c^2+2ab+2ac+2bc$。（2）代入得 $ab+ac+bc=18$。（3）用 6 个 $a\\times a$、7 个 $a\\times b$、2 个 $b\\times b$ 拼成 $2a+b$ 乘 $3a+2b$ 的长方形。", Rubric: []string{"第（1）题正确写出恒等式得2分；第（2）题代入求得18得2分；第（3）题拼成对应长方形得2分。"}},
		{ID: "q-29", Number: 29, Kind: "work", Points: 8, Prompt: "新定义", Answer: "$-4<m\\le -1$ 或 $1\\le m<4$", Explanation: "把 $m=1$ 代入定义，结合 $C,D$ 的坐标分类讨论得两个区间，并用割补法求得面积。", Rubric: []string{"写出两个区间并求得面积 36。"}},
		{ID: "q-1", Number: 1, Kind: "choice", Points: 3, Prompt: "轴对称图形", Options: []string{"实", "验", "中", "学"}, Answer: "C", Explanation: "中沿竖直中线折叠后两侧重合。", Rubric: []string{}},
	}
	findings := inspectAssessmentPlaceholders(items)
	byItem := map[string][]string{}
	for _, finding := range findings {
		byItem[finding.ItemID] = append(byItem[finding.ItemID], finding.Field)
	}
	has := func(id, field string) bool {
		for _, got := range byItem[id] {
			if got == field {
				return true
			}
		}
		return false
	}
	for _, id := range []string{"q-22", "q-23", "q-25", "q-26"} {
		if !has(id, "answer") {
			t.Fatalf("%s: placeholder answer not reported (%v)", id, byItem[id])
		}
	}
	for _, id := range []string{"q-21", "q-22", "q-23", "q-26", "q-29"} {
		if !has(id, "rubric") {
			t.Fatalf("%s: one-line rubric not reported (%v)", id, byItem[id])
		}
	}
	if has("q-21", "answer") || has("q-21", "explanation") {
		t.Fatalf("q-21 has a complete answer and explanation, must not be flagged: %v", byItem["q-21"])
	}
	if !has("q-29", "answer") {
		t.Fatalf("q-29: conclusion-only answer not reported (%v)", byItem["q-29"])
	}
	if len(byItem["q-1"]) != 0 {
		t.Fatalf("objective item must never be flagged: %v", byItem["q-1"])
	}
	for _, finding := range findings {
		if finding.Guidance == "" || finding.Problem == "" {
			t.Fatalf("finding lacks guidance: %+v", finding)
		}
	}
}

func TestParseAssessmentRepairFixesAcceptsRealShapes(t *testing.T) {
	shapes := []string{
		`{"fixes":[{"itemId":"q-22","answer":"完整解答","explanation":"完整解析","rubric":["作出对称点得2分","写出坐标得2分","找到点P得3分"]}]}`,
		"\u0060\u0060\u0060json\n{\"Fixes\":[{\"ItemId\":22,\"Answer\":\"完整解答\",\"Explanation\":\"完整解析\",\"Rubric\":\"步骤一得3分；步骤二得4分\"}]}\n\u0060\u0060\u0060",
		`[{"number":26,"reference_answer":"完整证明","rubric":["证得全等得3分","轨迹长4得3分","最小值3得3分"]}]`,
		`{"items":[{"item_id":"q-3","answer":"...","rubric":["a 得1分","b 得2分"]}]}`,
	}
	for index, shape := range shapes {
		fixes, err := parseAssessmentRepairFixes(shape)
		if err != nil || len(fixes) != 1 {
			t.Fatalf("shape %d: fixes=%v err=%v", index, fixes, err)
		}
		if !strings.HasPrefix(fixes[0].ItemID, "q-") {
			t.Fatalf("shape %d: itemId=%q", index, fixes[0].ItemID)
		}
		// A fix may carry only the fields it rewrites; it must carry at least the answer or the rubric.
		if (fixes[0].Answer == nil || *fixes[0].Answer == "") && len(fixes[0].Rubric) == 0 {
			t.Fatalf("shape %d: incomplete fix %+v", index, fixes[0])
		}
		if fixes[0].Explanation != nil && *fixes[0].Explanation == "" {
			t.Fatalf("shape %d: empty explanation must be treated as absent: %+v", index, fixes[0])
		}
	}
	if _, err := parseAssessmentRepairFixes("抱歉，我无法完成"); err == nil {
		t.Fatal("non-JSON repair reply must be reported")
	}
}

// Repair rewrites only the flagged written-response fields; prompts, options,
// points and clean items stay byte for byte, and the paper stays usable when
// the repair model call fails.
func TestRepairAssessmentQualityRewritesOnlyFlaggedFields(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	created := createTestAssessment(t, service, map[string]any{"title": "补全参考解答"})
	id := dshString(created, "id")
	original := []exam.AssessmentItem{
		{ID: "q-1", Number: 1, Kind: "choice", Prompt: "1+1=?", Options: []string{"1", "2"}, Answer: "B", Points: 5, Explanation: "2 等于 1+1。"},
		{ID: "q-2", Number: 2, Kind: "work", Prompt: "解方程 $x+1=3$ 并写出过程。", Answer: "移项得 $x=3-1=2$，所以 $x=2$，代入原方程检验成立。", Explanation: "移项得 $x=3-1=2$，代入检验成立。", Rubric: []string{"移项写出求解过程得 4 分", "得出 $x=2$ 并检验得 2 分"}, Points: 6},
		{ID: "q-3", Number: 3, Kind: "work", Prompt: "求证：偶数加偶数仍是偶数。", Answer: "证明见解析。", Explanation: "设两个偶数为 $2m$、$2n$，则它们的和为 $2(m+n)$，是 2 的倍数，所以仍是偶数。", Rubric: []string{"证明正确得 10 分。"}, Points: 10},
	}
	stored, err := service.store.GetAssessment(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	stored.Items = original
	if _, err := service.store.UpdateAssessment(ctx, stored, service.now()); err != nil {
		t.Fatal(err)
	}

	rounds := 0
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		var params map[string]any
		if err := json.Unmarshal(mustRaw(request.Params), &params); err != nil {
			t.Fatal(err)
		}
		system, _ := params["system"].(string)
		if !strings.Contains(system, "参考答案教研员") {
			t.Fatalf("repair must use the dedicated repair prompt, got %q", system[:40])
		}
		promptText := dshString(dshMap(dshSlice(params["messages"])[0]), "content")
		for _, need := range []string{"q-3", "证明见解析", "评分要点"} {
			if !strings.Contains(promptText, need) {
				t.Fatalf("repair prompt lacks %q", need)
			}
		}
		if strings.Contains(promptText, "\"itemId\": \"q-2\"") {
			t.Fatalf("clean item q-2 must not be sent for repair: %s", promptText)
		}
		rounds++
		return mustRaw(map[string]any{"text": `{"fixes":[{"itemId":"q-3","answer":"设两个偶数为 $2m$ 和 $2n$（$m,n$ 为整数），则 $2m+2n=2(m+n)$，因为 $m+n$ 是整数，所以 $2(m+n)$ 是偶数，即偶数加偶数仍是偶数。","rubric":["设两个偶数为 $2m$、$2n$ 得 3 分","写成 $2m+2n=2(m+n)$ 并说明是 2 的倍数得 5 分","得出结论：偶数加偶数仍是偶数得 2 分"]} ]}`}), nil
	}
	repaired, report := service.repairAndSaveAssessment(ctx, nil, stored)
	if rounds != 1 {
		t.Fatalf("repair rounds = %d, want 1", rounds)
	}
	if report["found"].(int) == 0 {
		t.Fatalf("report = %#v", report)
	}
	if remaining, _ := report["remaining"].([]string); len(remaining) != 0 {
		t.Fatalf("defects remain after repair: %v", remaining)
	}
	if !strings.Contains(assessmentAnswerText(repaired.Items[2].Answer), "2(m+n)") || len(repaired.Items[2].Rubric) != 3 {
		t.Fatalf("q-3 was not repaired: %+v", repaired.Items[2])
	}
	// Untouched items and fields stay identical.
	if repaired.Items[0].Prompt != original[0].Prompt || repaired.Items[0].Answer != original[0].Answer || repaired.Items[0].Explanation != original[0].Explanation {
		t.Fatalf("objective item changed: %+v", repaired.Items[0])
	}
	if repaired.Items[1].Prompt != original[1].Prompt || assessmentAnswerText(repaired.Items[1].Answer) != assessmentAnswerText(original[1].Answer) || strings.Join(repaired.Items[1].Rubric, "|") != strings.Join(original[1].Rubric, "|") {
		t.Fatalf("clean written-response item changed: %+v", repaired.Items[1])
	}
	if repaired.Items[2].Prompt != original[2].Prompt || repaired.Items[2].Points != 10 || repaired.Items[2].ID != "q-3" {
		t.Fatalf("repair must not change prompt/points/id: %+v", repaired.Items[2])
	}
	pending, _ := service.store.GetAssessment(ctx, id)
	if pending.Items[2].Answer == original[2].Answer {
		t.Fatalf("repaired item was not persisted")
	}
	backup, err := readLimitedAssessmentText(service.store.AssessmentWorkDir(id), "assessment.json")
	if err != nil || !strings.Contains(backup, "2(m+n)") {
		t.Fatalf("work directory backup not refreshed: %v", err)
	}

	// Repair model failure: the authored paper is kept as-is, no data loss.
	broken, _ := newTestService(t)
	createdBroken := createTestAssessment(t, broken, map[string]any{"title": "补全失败保留", "items": []map[string]any{
		{"kind": "work", "prompt": "求证：偶数加偶数仍是偶数。", "answer": "证明见解析。", "rubric": []string{"证明正确得 10 分。"}, "points": 10, "explanation": "设两个偶数为 $2m$、$2n$，则和为 $2(m+n)$，是 2 的倍数。"},
	}})
	brokenID := dshString(createdBroken, "id")
	value, _ := broken.store.GetAssessment(ctx, brokenID)
	broken.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		return nil, errors.New("repair model unavailable")
	}
	kept, keptReport := broken.repairAndSaveAssessment(ctx, nil, value)
	if len(kept.Items) != 1 || assessmentAnswerText(kept.Items[0].Answer) != "证明见解析。" {
		t.Fatalf("repair failure lost the authored paper: %+v", kept.Items)
	}
	if remaining, _ := keptReport["remaining"].([]string); len(remaining) == 0 {
		t.Fatalf("unrepaired defects must be reported honestly: %#v", keptReport)
	}
}
