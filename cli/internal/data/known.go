package data

// Data collectors our company map names that neither list we build from holds: the Meta Pixel and Meta's ad network,
// Snapchat's, Pinterest's and Bing's pixels, TikTok's logs, Firebase's, and location-data brokers. The Privatize app
// blocks them, so `privatize block` does too.
//
// Left out on purpose: companies' own websites (hubspot.com, klaviyo.com, optimizely.com), and Apple's system and
// location addresses (xp.apple.com, ls-apple.com), which parts of macOS need.
var knownDomains = []string{
	"an.facebook.com", "facebook.net", "graph.facebook.com", "graph.instagram.com",
	"tr.snapchat.com", "ct.pinterest.com", "bat.bing.com", "byteoversea.com",
	"firebaselogging-pa.googleapis.com", "urbanairship.com",
	"fogdatascience.com", "outlogic.io", "predicio.fr", "venntel.com", "veraset.com",
}

// Addresses under blocked domains that apps and sites ask for: a hosts file blocks exact addresses only.
var knownHosts = []string{
	"www.googletagmanager.com", "region1.google-analytics.com", "c.amazon-adsystem.com", "app.adjust.com", // listed domains, but not in the short lists
	"connect.facebook.net", "log.byteoversea.com", "mon.byteoversea.com", "combine.urbanairship.com", "device-api.urbanairship.com",
}

// KnownDomains are blocked with every address under them.
func KnownDomains() []string { return knownDomains }

// KnownHosts are the known domains and the addresses under them, one by one, for a hosts file.
func KnownHosts() []string { return append(append([]string(nil), knownDomains...), knownHosts...) }
