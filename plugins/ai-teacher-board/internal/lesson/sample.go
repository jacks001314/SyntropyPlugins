package lesson

const SampleIdempotencyKey = "builtin-pythagoras-v1"

func Sample() (Lesson, error) {
	value := Lesson{
		Title: "勾股定理：从图形到计算", CourseTitle: "初中几何", UnitTitle: "三角形",
		Summary:  "从 3、4、5 直角三角形出发，理解平方和并完成代入计算。",
		Language: "zh-CN", Level: "基础", EstimatedMinutes: 18,
		Tags: []string{"几何", "勾股定理"}, Objectives: []string{"理解勾股定理的几何意义", "会用勾股定理求斜边"},
		Concepts:     []Concept{{ID: "right-triangle", Label: "直角三角形"}, {ID: "pythagorean-theorem", Label: "勾股定理"}, {ID: "hypotenuse", Label: "斜边"}},
		Sources:      []Source{{Label: "内置几何示例", Reference: "builtin://pythagoras"}},
		SourceFormat: "syntropy.ai-teacher-board/structured-v1",
		Steps: []Step{
			{ID: "goal", Title: "从具体图形出发", Say: "先看一个具体的直角三角形。两条直角边分别是 3 和 4，我们先找出直角对面的斜边。", Goal: 1, ConceptIDs: []string{"right-triangle", "hypotenuse"}, Ops: []Op{{Type: "title", Text: "勾股定理"}, {Type: "p", Text: "直角边：a、b　斜边：c"}, {Type: "note", Text: "斜边永远对着直角，也是最长边"}}},
			{ID: "diagram", Title: "把关系画出来", Say: "从图上量一量，这个三角形的斜边正好是 5。3、4、5 能组成一个直角三角形。", ConceptIDs: []string{"right-triangle"}, Ops: []Op{{Type: "svg", Caption: "边长为 3、4、5 的直角三角形", SVG: "<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 480 300'><polygon points='80,240 380,240 80,60' fill='none' stroke='#173d36' stroke-width='3'/><rect x='80' y='220' width='20' height='20' fill='none' stroke='#173d36' stroke-width='2'/><text x='58' y='258' font-size='18' fill='#173d36'>A</text><text x='385' y='258' font-size='18' fill='#173d36'>B</text><text x='60' y='52' font-size='18' fill='#173d36'>C</text><text x='48' y='155' font-size='18' fill='#173d36'>3</text><text x='225' y='270' font-size='18' fill='#173d36'>4</text><text x='245' y='135' font-size='18' fill='#173d36'>5</text></svg>"}}},
			{ID: "theorem", Title: "发现规律", Say: "关键不是边长直接相加，而是把边长平方。两条直角边的平方和，等于斜边的平方。", Goal: 1, ConceptIDs: []string{"pythagorean-theorem"}, Ops: []Op{{Type: "math", TeX: "a^2 + b^2 = c^2"}, {Type: "note", Text: "两直角边平方和 = 斜边平方"}}},
			{ID: "worked-example", Title: "代入计算", Say: "题目给出 a 等于 6，b 等于 8。先算平方和，再开平方，斜边 c 等于 10。", Goal: 2, ConceptIDs: []string{"pythagorean-theorem", "hypotenuse"}, Ops: []Op{{Type: "p", Text: "例：a=6，b=8，求 c"}, {Type: "math", TeX: "c^2 = 6^2 + 8^2 = 36 + 64 = 100"}, {Type: "math", TeX: "c = \\sqrt{100} = 10"}}, Check: &Check{ID: "hypotenuse-6-8", Kind: "number", Prompt: "直角边为 6 和 8 时，斜边 c 是多少？", Answer: 10, Hints: []string{"先把两条直角边分别平方。", "36 + 64 等于多少？"}, Explanation: "6² + 8² = 100，所以 c = √100 = 10。", ConceptIDs: []string{"pythagorean-theorem", "hypotenuse"}}},
			{ID: "summary", Title: "今日小结", Say: "最后抓住两个要点：平方的是边，不是角；求斜边用加法，已知斜边求直角边才用减法。", Goal: 2, ConceptIDs: []string{"pythagorean-theorem"}, Ops: []Op{{Type: "h", Text: "今日小结"}, {Type: "list", Items: []string{"先认准直角和斜边", "a²+b²=c²，求斜边用加法", "先平方和，再开平方"}}}, Check: &Check{ID: "summary-choice", Kind: "choice", Prompt: "已知两条直角边，求斜边时应该怎样操作？", Options: []string{"两条边直接相加", "两条边的平方和再开平方", "斜边平方减去一条直角边"}, Answer: 1, Hints: []string{"回到公式 a²+b²=c²。"}, Explanation: "先求平方和，再开平方得到 c。", ConceptIDs: []string{"pythagorean-theorem"}}},
		},
	}
	return value, value.Normalize()
}
