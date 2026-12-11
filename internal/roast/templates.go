// Package roast writes the jokes. Ground rules, enforced by review and tests:
// jokes are about the situation and the code, never about a person's traits;
// no slurs, no body or identity humour, nothing mean. The punchline is always
// "this knowledge should be shared", not "this person is bad".
package roast

// Placeholders: {name} person (first name when unambiguous), {dir} directory
// without trailing slash, {action} what breaks ("issue refunds"), {pct}
// percentage, {months} months since last commit, {files} file count, {n} bus
// factor, {names} key people joined with "and", {owner} CODEOWNERS handle,
// {pattern} CODEOWNERS pattern, {count} number of directories.

var headlines = map[string][]string{
	"zero": {
		"Bus factor 0. The bus already came. Most of this code was understood by people who have moved on.",
		"Bus factor 0: you're not maintaining this code, you're curating it.",
		"Bus factor 0. This repo is a museum, and nobody works at the gift shop.",
		"Bus factor 0. The knowledge left the building, and it didn't leave a forwarding address.",
		"Bus factor 0. Congratulations on your inherited codebase.",
	},
	"one": {
		"Bus factor 1. If {name} wins the lottery, this repo becomes a hobby project.",
		"Bus factor 1: {name} is load-bearing.",
		"Bus factor 1. {name} isn't a developer, {name} is critical infrastructure.",
		"Bus factor 1. If {name} goes off-grid for a week, so does this repo.",
		"Bus factor 1. The disaster recovery plan is a well-rested {name}.",
		"Bus factor 1. {name} should be in the risk register, right under \"datacenter fire\".",
		"Bus factor 1. Somewhere, {name}'s out-of-office reply is a production incident waiting to happen.",
	},
	"two": {
		"Bus factor 2. {names} should never share a ride to the airport.",
		"Bus factor 2: {names} are the whole bus. Don't let them carpool.",
		"Bus factor 2. It's not a team, it's a duet: {names}.",
		"Bus factor 2. {names} hold this repo up like two very tired load-bearing walls.",
		"Bus factor 2. Schedule {names}' vacations on different weeks. Forever.",
	},
	"few": {
		"Bus factor {n}. A small bus, but a bus. {names} carry most of the knowledge.",
		"Bus factor {n}. Respectable. You'd have to lose {names} all at once.",
		"Bus factor {n}. Not bad! The team offsite can have more than one table.",
		"Bus factor {n}. Knowledge is spread around a bit. Keep pairing.",
	},
	"many": {
		"Bus factor {n}. You'd need a whole bus. Respect.",
		"Bus factor {n}. Knowledge is spread out like a healthy team. Suspicious, but congrats.",
		"Bus factor {n}. This team could survive everyone booking the same vacation week. Almost.",
		"Bus factor {n}. Your knowledge is replicated better than your database.",
	},
	"dormant": {
		"Last commit was {months} months ago. This repo isn't at risk, it's hibernating.",
		"Nobody has committed in {months} months. The bus factor is academic; the bus left.",
	},
}

var singleOwner = []string{
	"If {name} wins the lottery, nobody can {action}.",
	"{name} is the only person who really understands {dir}/. Keep {name} away from recruiters and lottery tickets.",
	"{dir}/ has a bus factor of 1. That's not a team, that's a solo act starring {name}.",
	"{name} wrote {pct}% of {dir}/. Everyone else is just visiting.",
	"The documentation for {dir}/ is stored in {name}'s head. No backups.",
	"{name} taking a two-week vacation is now a business continuity event for {dir}/.",
	"{dir}/: single point of failure, first name {name}.",
	"Every design decision in {dir}/ has the same author: {name}.",
	"{name}'s notice period is the {dir}/ roadmap.",
	"The {dir}/ on-call rotation is {name}, then {name}, then {name}.",
	"{dir}/ was built by {name}, is maintained by {name}, and will be explained by {name}. Hopefully.",
	"Ask anyone how {dir}/ works and they'll say \"ask {name}\".",
	"If {name} ever takes a sabbatical, {dir}/ takes one too.",
	"{dir}/ has exactly one reviewer who knows what they're approving: {name}.",
	"Somebody pair with {name} on {dir}/ before {name} discovers gardening.",
	"{name} holds the only key to {dir}/. Time to cut a spare.",
	"Every PR to {dir}/ is really a question for {name}.",
	"{dir}/ is a solo album by {name}. {files} tracks, no features.",
}

var archaeological = []string{
	"Archaeological site: {dir}/ was last understood by {name}, who left {months} months ago. Bring a brush.",
	"{dir}/ is held together by {name}'s code and everyone's good intentions. {name} left {months} months ago.",
	"Nobody here has really understood {dir}/ since {name} moved on. Here be dragons.",
	"{dir}/ is legacy code in the truest sense: {name} left it to you {months} months ago.",
	"Excavation notice: {dir}/ contains {files} files from the {name} era. Handle with gloves.",
	"{name} left {months} months ago and took the {dir}/ manual with them.",
	"{dir}/ runs on vibes and the memory of {name}.",
	"{dir}/ still works exactly how {name} left it {months} months ago. Nobody knows why. Nobody asks.",
	"Carbon dating places the last real understanding of {dir}/ about {months} months ago, with {name}.",
}

var orphaned = []string{
	"{dir}/ has no identifiable author at all. It was written by robots, for robots.",
	"Nobody owns {dir}/. It just appeared one day, fully formed, like a legend.",
	"{dir}/ is an orphan: {files} files, zero people who claim to understand them.",
}

var concentrated = []string{
	"{name} authors {pct}% of {dir}/. The other authors are mostly moral support.",
	"{dir}/ is technically a team effort. The team is {pct}% {name}.",
	"{dir}/ has a bus factor of {n}, but {name} is doing {pct}% of the driving.",
	"On paper {dir}/ is shared. In practice it's {name}'s, with {pct}% of the files.",
}

var ownerDeparted = []string{
	"CODEOWNERS still lists {owner} for {pattern}. They left {months} months ago. Reviews may be slow.",
	"{owner} is in CODEOWNERS for {pattern} but hasn't committed in {months} months. Code review is now a waiting game.",
	"PRs touching {pattern} are waiting for {owner}, who moved on {months} months ago. Update CODEOWNERS?",
}

var ownerGhost = []string{
	"CODEOWNERS says {owner} owns {pattern}. git log has never heard of them.",
	"{owner} owns {pattern} in CODEOWNERS but has never committed here. Bold management strategy.",
	"{owner} is listed for {pattern}, yet left no fingerprints in history. A true ghost owner.",
}

var ownerStamp = []string{
	"{owner} owns {pattern} on paper and zero files in practice. Professional approver.",
	"{owner} reviews {pattern} but authors none of it. Trust, but verify.",
}

var shadowOwner = []string{
	"{name} holds {pct}% of the knowledge in {dir}/ but isn't in CODEOWNERS for it. Unofficial owner, official bus factor.",
	"CODEOWNERS forgot to mention that {dir}/ is actually {name}'s ({pct}% of files).",
}

var soleKeyPerson = []string{
	"{name} is the sole key person for {count} directories. {name} doesn't need a promotion, {name} needs a clone.",
	"{name} is the bus factor for {count} different directories. That's not a role, that's a load test.",
}

// actions maps common directory names to what would stop working.
var actions = map[string]string{
	"refund": "issue refunds", "refunds": "issue refunds",
	"billing": "bill anyone", "invoice": "send invoices", "invoices": "send invoices", "invoicing": "send invoices",
	"payment": "take payments", "payments": "take payments", "checkout": "check anyone out",
	"ledger": "balance the books", "accounting": "balance the books",
	"auth": "log anyone in", "authn": "log anyone in", "login": "log anyone in", "authz": "check permissions",
	"permissions": "check permissions", "rbac": "check permissions", "sso": "log anyone in",
	"deploy": "deploy", "deployment": "deploy", "deployments": "deploy", "infra": "touch the infrastructure",
	"infrastructure": "touch the infrastructure", "terraform": "change the infrastructure", "k8s": "touch the cluster",
	"helm": "touch the cluster", "ops": "keep the lights on",
	"migrations": "run a migration", "migration": "run a migration", "db": "touch the database",
	"database": "touch the database", "schema": "change the schema", "sql": "touch the database",
	"api": "change the API", "apis": "change the API", "graphql": "change the API", "proto": "change the protocol",
	"web": "ship a UI change", "ui": "ship a UI change", "frontend": "ship a UI change", "app": "ship the app",
	"mobile": "ship the mobile app", "ios": "ship the iOS app", "android": "ship the Android app",
	"docs": "update the docs", "doc": "update the docs",
	"ci": "fix the build", ".github": "fix the build", "build": "fix the build", "scripts": "run the scripts",
	"search": "find anything", "notifications": "notify anyone", "email": "send an email", "emails": "send an email",
	"cache": "clear the cache", "queue": "process the queue", "worker": "run background jobs", "workers": "run background jobs",
	"jobs": "run background jobs", "cron": "run the cron jobs", "scheduler": "schedule anything",
	"pricing": "change a price", "shipping": "ship an order", "orders": "process an order", "cart": "fill a cart",
	"crypto": "rotate a key", "security": "patch a vulnerability", "secrets": "rotate a secret",
	"metrics": "read a dashboard", "monitoring": "notice an outage", "observability": "notice an outage",
	"logging": "read the logs", "analytics": "answer \"how many users do we have?\"", "reports": "run a report",
	"reporting": "run a report", "ml": "retrain the model", "models": "retrain the model", "etl": "load the data",
	"pipeline": "run the pipeline", "pipelines": "run the pipeline", "sync": "sync anything",
	"kernel": "boot", "compiler": "compile anything", "parser": "parse anything", "cli": "run the CLI",
	"cmd": "run the binary", "config": "change a setting", "i18n": "translate a string", "l10n": "translate a string",
	"legacy": "touch the legacy system", "vendor": "update a dependency", "test": "trust the tests", "tests": "trust the tests",
}
