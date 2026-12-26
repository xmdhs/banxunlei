package rules

// DefaultJavaPeerIDRules aligns 1:1 with PeerBanHelper's profile.yml peer-id-blacklist defaults.
var DefaultJavaPeerIDRules = []string{
	`{"method":"STARTS_WITH","content":"-hp"}`,
	`{"method":"STARTS_WITH","content":"-xm"}`,
	`{"method":"STARTS_WITH","content":"-dt"}`,
	`{"method":"CONTAINS","content":"-rn0.0.0"}`,
	`{"method":"STARTS_WITH","content":"-sd"}`,
	`{"method":"STARTS_WITH","content":"-xf"}`,
	`{"method":"STARTS_WITH","content":"-qd"}`,
	`{"method":"STARTS_WITH","content":"-bn"}`,
	`{"method":"STARTS_WITH","content":"-dl"}`,
	`{"method":"STARTS_WITH","content":"-ts"}`,
	`{"method":"STARTS_WITH","content":"-fg"}`,
	`{"method":"STARTS_WITH","content":"-tt"}`,
	`{"method":"STARTS_WITH","content":"-nx"}`,
	`{"method":"CONTAINS","content":"cacao"}`,
	`{"method":"EQUALS","content":"Unknown"}`,
	`{"method":"EQUALS","content":"未知"}`,
}

// DefaultJavaClientNameRules aligns 1:1 with PeerBanHelper's profile.yml client-name-blacklist defaults.
var DefaultJavaClientNameRules = []string{
	`{"method":"STARTS_WITH","content":"hp/torrent"}`,
	`{"method":"STARTS_WITH","content":"hp "}`,
	`{"method":"STARTS_WITH","content":"dt/torrent"}`,
	`{"method":"STARTS_WITH","content":"dt "}`,
	`{"method":"STARTS_WITH","content":"xm/torrent"}`,
	`{"method":"STARTS_WITH","content":"xm "}`,
	`{"method":"STARTS_WITH","content":"taipei-torrent"}`,
	`{"method":"CONTAINS","content":"rain 0.0.0"}`,
	`{"method":"CONTAINS","content":"gopeed dev"}`,
	`{"method":"STARTS_WITH","content":"xfplay"}`,
	`{"method":"CONTAINS","content":"StellarPlayer"}`,
	`{"method":"CONTAINS","content":"SP "}`,
	`{"method":"CONTAINS","content":"flashget"}`,
	`{"method":"CONTAINS","content":"tudou"}`,
	`{"method":"CONTAINS","content":"torrentstorm"}`,
	`{"method":"CONTAINS","content":"qqdownload"}`,
	`{"method":"STARTS_WITH","content":"qbittorrent/3.3.15"}`,
	`{"method":"STARTS_WITH","content":"github.com/thank423/trafficconsume"}`,
	`{"method":"STARTS_WITH","content":"ޭ__"}`,
	`{"method":"STARTS_WITH","content":"Unknown ["}`,
	`{"method":"STARTS_WITH","content":"Gopeed bt-exp"}`,
	`{"method":"STARTS_WITH","content":"Gopeed bt-"}`,
	`{"method":"STARTS_WITH","content":"pcdn-filler"}`,
}
