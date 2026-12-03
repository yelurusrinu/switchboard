package store

// An OrgUnit is one box in the organisation tree. Match lists extra words that tie records to the unit.
type OrgUnit struct {
	ID        string
	Parent    string
	Name      string
	Kind      string
	About     string
	Lead      string
	People    []string
	Assets    []string
	Stock     []string
	Customers []string
	Docs      []string
	Systems   []string
	Match     []string
}

func OrgUnits(pack string) []OrgUnit { return orgTrees[pack] }

var orgTrees = map[string][]OrgUnit{
	PackSoftware: {
		{ID: "sw", Name: "Software company", Kind: "organisation", About: "Payments and checkout product, sold to enterprise customers.",
			Systems: []string{"Jira", "PagerDuty on-call", "Feature flags", "CRM", "Slack"}},
		{ID: "sw-eng", Parent: "sw", Name: "Engineering", Kind: "division", Lead: "neha", Docs: []string{"DOC-WHO"}},
		{ID: "sw-payments", Parent: "sw-eng", Name: "Payments team", Kind: "team", Lead: "neha", People: []string{"neha", "rohan"},
			Assets: []string{"payments-api"}, Stock: []string{"fast_refunds"}, Docs: []string{"DOC-RB-PAY", "DOC-SEV-POLICY", "DOC-PM-0231", "DOC-SLACK-PAY"},
			Systems: []string{"Jira", "PagerDuty on-call"}, Match: []string{"payments"}},
		{ID: "sw-checkout", Parent: "sw-eng", Name: "Checkout team", Kind: "team", Lead: "ananya", People: []string{"ananya"},
			Assets: []string{"checkout-web"}, Stock: []string{"checkout_v2"}, Docs: []string{"DOC-PRD-31"}, Match: []string{"checkout"}},
		{ID: "sw-platform", Parent: "sw-eng", Name: "Platform / SRE", Kind: "team", About: "Lead: Arjun Iyer, SRE lead (databases, pools, queues).",
			Assets: []string{"notifications-worker"}, Stock: []string{"webhook_retry_v2"}, Match: []string{"webhook"}},
		{ID: "sw-identity", Parent: "sw-eng", Name: "Identity team", Kind: "team", About: "On-call: Sana Qureshi.",
			Assets: []string{"auth-service"}, Stock: []string{"new_login_ui"}, Match: []string{"login", "auth"}},
		{ID: "sw-release", Parent: "sw-eng", Name: "Release management", Kind: "team", Docs: []string{"DOC-FREEZE"}, Match: []string{"freeze", "deploy"}},
		{ID: "sw-support", Parent: "sw", Name: "Customer support", Kind: "division", Lead: "priya", People: []string{"priya"},
			Customers: []string{"ACC-101", "ACC-207"}, Docs: []string{"DOC-SUPPORT-CHAT"}, Systems: []string{"CRM"}, Match: []string{"zenith", "acme", "refund"}},
	},
	PackFactory: {
		{ID: "fa", Name: "Plant", Kind: "organisation", About: "One plant: two production lines, a packing hall, maintenance, stores and safety.",
			Systems: []string{"CMMS (work orders)", "Stores inventory", "Team chat"}},
		{ID: "fa-prod", Parent: "fa", Name: "Production", Kind: "department"},
		{ID: "fa-line1", Parent: "fa-prod", Name: "Line 1", Kind: "line", Assets: []string{"M-7"}},
		{ID: "fa-line2", Parent: "fa-prod", Name: "Line 2", Kind: "line", Lead: "ravi", People: []string{"ravi"}, Assets: []string{"P-3"},
			Docs: []string{"DOC-P3-MAN", "DOC-P3-CHAT"}, Match: []string{"pump"}},
		{ID: "fa-packing", Parent: "fa-prod", Name: "Packing hall", Kind: "line", Lead: "murugan", People: []string{"murugan"}, Assets: []string{"C-2"},
			Docs: []string{"DOC-C2-TA"}, Match: []string{"conveyor", "gearbox"}},
		{ID: "fa-maint", Parent: "fa", Name: "Maintenance & reliability", Kind: "department", Lead: "suresh", People: []string{"suresh", "meena"},
			Docs: []string{"DOC-WHO-BEARING"}, Systems: []string{"CMMS (work orders)"}, Match: []string{"WO-"}},
		{ID: "fa-stores", Parent: "fa", Name: "Stores", Kind: "department", Stock: []string{"BRG-6205", "SEAL-M65", "BELT-B52", "OIL-68"}, Systems: []string{"Stores inventory"}},
		{ID: "fa-safety", Parent: "fa", Name: "Safety office", Kind: "department", Docs: []string{"DOC-SAFE-CIRC", "DOC-LOTO"}},
	},
	PackFieldService: {
		{ID: "fs", Name: "Service company", Kind: "organisation", About: "Installs and repairs split ACs at customers' homes.",
			Systems: []string{"CRM", "Ticketing", "Parts depot"}},
		{ID: "fs-ho", Parent: "fs", Name: "Head office", Kind: "office", Docs: []string{"DOC-WARRANTY", "DOC-WARRANTY-OLD", "DOC-E4-BULL"}, Match: []string{"warranty"}},
		{ID: "fs-chennai", Parent: "fs", Name: "Chennai region", Kind: "region", Lead: "dinesh"},
		{ID: "fs-south", Parent: "fs-chennai", Name: "Chennai south crew · Van 12", Kind: "crew", Lead: "karthik", People: []string{"karthik"},
			Customers: []string{"CUST-204", "CUST-311"}, Stock: []string{"CAP-35", "GAS-R32"}, Docs: []string{"DOC-E4-CHAT"},
			Systems: []string{"CRM", "Ticketing"}, Match: []string{"cx18", "cx12", "adyar", "velachery"}},
		{ID: "fs-boards", Parent: "fs-chennai", Name: "Boards & sensors", Kind: "team", Lead: "priya-s", People: []string{"priya-s"},
			Docs: []string{"DOC-WHO-SERVICE"}, Match: []string{"pcb", "sensor"}},
		{ID: "fs-depot", Parent: "fs-chennai", Name: "Chennai depot", Kind: "depot", People: []string{"dinesh"}, Stock: []string{"SNS-T1", "PCB-CX18"},
			Systems: []string{"Parts depot"}, Match: []string{"sns-t1", "out of stock"}},
	},
}
