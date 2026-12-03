import base64, pathlib, html
here = pathlib.Path('.')
img = lambda n: 'data:image/webp;base64,' + base64.b64encode((here / f'{n}.webp').read_bytes()).decode()
owl = (pathlib.Path.home() / 'Data/Projects/jcode-manager/web/public/pets/owl.svg').read_text()
owl_uri = 'data:image/svg+xml;base64,' + base64.b64encode(owl.encode()).decode()
pets = ''.join(
  f'<img src="data:image/svg+xml;base64,{base64.b64encode((pathlib.Path.home() / "Data/Projects/jcode-manager/web/public/pets" / f"{k}.svg").read_bytes()).decode()}" alt="{k}" />'
  for k in ['owl','cat','fox','panda','penguin','bunny','shiba'])

def feature(eyebrow, title, body, bullets, shot, alt, flip=False):
  lis = ''.join(f'<li>{b}</li>' for b in bullets)
  return f'''
  <section class="feature{' flip' if flip else ''}">
    <div class="copy">
      <p class="eyebrow">{eyebrow}</p>
      <h3>{title}</h3>
      <p class="lead">{body}</p>
      <ul class="ticks">{lis}</ul>
    </div>
    <figure class="shot"><img loading="lazy" src="{img(shot)}" alt="{html.escape(alt)}" /></figure>
  </section>'''

features = ''.join([
  feature('Run & watch', 'Every agent, one screen',
    'jcode, Claude Code, Codex and plain terminals, side by side. See what is working, what finished, and, most of all, what is waiting on you.',
    ['<b>Needs you</b> surfaces the agents blocked on a question, a permission or an open task',
     'Group sessions by client or project; drag to organise',
     'Spend today and this week, per agent, from real usage (not estimates)'],
    'home', 'Dispatch home: groups of sessions, agents that need you, today\'s spend'),
  feature('Follow the work', 'Watch a session think, plan and ship',
    'A live transcript with the agent\'s plan beside it, the files it changed, and the branch it is on. Queue the next instruction while it works.',
    ['Plan and tasks update as the agent works; tick, add or reassign',
     'Changes, context window and limits in one side panel, warned before it fills',
     'Fork a session, open the folder in your editor, or turn it into a full-width tab'],
    'session', 'A running session with transcript, plan and changes', flip=True),
  feature('Inbox', 'Only the threads where the ball is with you',
    'Gmail and Slack in one list, filtered to what actually waits on you. Reply in Gmail and it moves itself to Done. Their next message brings it back.',
    ['Labels and channels become folders; DMs and mentions sort themselves',
     'Keyboard first: <kbd>j</kbd>/<kbd>k</kbd> to move, <kbd>e</kbd> done, <kbd>s</kbd> snooze, <kbd>t</kbd> make it a task',
     'Full email with attachments and images; reply and react to Slack in place'],
    'inbox', 'Dispatch Inbox with Gmail and Slack threads'),
  feature('The unlock', 'Hand it over to an expert',
    'One click turns a client email into work. Start a new agent briefed with the whole conversation, or send it to the session already working on that client\'s code.',
    ['The brief writes itself: sender, thread and link, ready for your one-line ask',
     'Suggests the right expert: the session in the project the email mentions',
     'Then the email shows that agent\'s live status and a link, instead of a button'],
    'handover', 'Hand over to an expert: new session or one already on it', flip=True),
  feature('Signal, not noise', 'Gmail-style filters, and rules that stick',
    'Search with the syntax you already know. Like what you see? Save it as a rule and those emails never reach your Inbox again.',
    ['<code>from:</code> <code>to:</code> <code>subject:</code> <code>in:</code> <code>is:unread</code> <code>newer_than:2d</code> <code>-from:</code>',
     'Each rule shows how many items it is hiding, so an over-eager rule is obvious',
     'Leave out a sender without losing client emails that merely copy them'],
    'filters', 'Gmail-style filtering in the Inbox'),
  feature('One list', 'Tasks from every agent and every inbox',
    'Agents\' plans, the things they need from you, and the emails you turned into to-dos, in one place. List, board, or by project.',
    ['What needs you is flagged, across all agents at once',
     'Every task links back to the session or thread it came from',
     'Archived work drops out on its own'],
    'tasks', 'Tasks across agents grouped by project', flip=True),
  feature('Ask anything', 'An assistant that knows the page you are on',
    'Press <kbd>⌘</kbd><kbd>J</kbd> and ask. It sees what you see, answers from it, and proposes actions: mark done, snooze, reply, hand over. Nothing runs until you confirm.',
    ['One lasting assistant with memory: it learns your clients, people and preferences',
     'Proposals are editable cards; replies are drafts until you press send',
     'Choosing who takes work happens right in the chat'],
    'assistant', 'The page-aware assistant proposing a hand-over'),
])

page = f'''<!doctype html>
<html lang="en"><head><meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>Dispatch: one home for your agents and the work that waits on you</title>
<link rel="icon" href="{owl_uri}" />
<style>
:root {{ --bg:#0b1117; --bg2:#0f1822; --card:#131e2a; --line:#1f2d3b; --fg:#e6edf3; --muted:#9fb0c0; --subtle:#6b7d8f; --teal:#2dd4bf; --teal2:#0f9f8f; --amber:#f5b544; }}
* {{ box-sizing:border-box; }}
html {{ scroll-behavior:smooth; }}
body {{ margin:0; background:var(--bg); color:var(--fg); font:16px/1.6 ui-sans-serif, -apple-system, "SF Pro Text", Inter, system-ui, sans-serif; -webkit-font-smoothing:antialiased; }}
a {{ color:var(--teal); text-decoration:none; }}
.wrap {{ max-width:1180px; margin:0 auto; padding:0 28px; }}
nav {{ position:sticky; top:0; z-index:10; backdrop-filter:saturate(1.4) blur(10px); background:rgba(11,17,23,.72); border-bottom:1px solid var(--line); }}
nav .wrap {{ display:flex; align-items:center; gap:14px; height:60px; }}
nav img {{ width:30px; height:30px; }}
nav b {{ font-size:17px; letter-spacing:.2px; }}
nav .links {{ margin-left:auto; display:flex; gap:22px; font-size:14px; }}
nav .links a {{ color:var(--muted); }} nav .links a:hover {{ color:var(--fg); }}
.pill {{ display:inline-block; font-size:12.5px; color:var(--teal); border:1px solid rgba(45,212,191,.35); background:rgba(45,212,191,.08); padding:4px 12px; border-radius:999px; }}
header.hero {{ position:relative; overflow:hidden; padding:84px 0 40px; text-align:center;
  background: radial-gradient(900px 420px at 50% -10%, rgba(45,212,191,.22), transparent 70%), radial-gradient(600px 300px at 85% 10%, rgba(245,181,68,.08), transparent 70%); }}
.hero img.mark {{ width:108px; height:108px; filter:drop-shadow(0 18px 40px rgba(45,212,191,.35)); }}
.hero h1 {{ font-size:clamp(38px,5.4vw,64px); line-height:1.05; letter-spacing:-1.6px; margin:18px auto 14px; max-width:15ch; }}
.hero h1 em {{ font-style:normal; background:linear-gradient(90deg,#5eead4,#2dd4bf 40%,#f5b544); -webkit-background-clip:text; background-clip:text; color:transparent; }}
.hero p.sub {{ font-size:19px; color:var(--muted); max-width:640px; margin:0 auto 28px; }}
.cta {{ display:inline-flex; gap:12px; flex-wrap:wrap; justify-content:center; }}
.btn {{ display:inline-flex; align-items:center; gap:8px; padding:11px 20px; border-radius:12px; font-weight:600; font-size:15px; }}
.btn.primary {{ background:var(--teal); color:#062a26; }} .btn.ghost {{ border:1px solid var(--line); color:var(--fg); }}
.hero .frame {{ margin:52px auto 0; max-width:1100px; border-radius:18px; border:1px solid var(--line); overflow:hidden; box-shadow:0 40px 120px -20px rgba(0,0,0,.7), 0 0 0 1px rgba(45,212,191,.08); }}
.hero .frame img {{ display:block; width:100%; }}
section.block {{ padding:88px 0; border-top:1px solid var(--line); }}
.eyebrow {{ text-transform:uppercase; letter-spacing:1.6px; font-size:12px; color:var(--teal); margin:0 0 10px; font-weight:600; }}
h2 {{ font-size:clamp(28px,3.4vw,42px); letter-spacing:-.8px; line-height:1.12; margin:0 0 14px; }}
h3 {{ font-size:28px; letter-spacing:-.5px; line-height:1.15; margin:0 0 12px; }}
.lead {{ color:var(--muted); font-size:17px; margin:0 0 18px; }}
.center {{ text-align:center; }} .center .lead {{ max-width:720px; margin-left:auto; margin-right:auto; }}
.pains {{ display:grid; grid-template-columns:repeat(3,1fr); gap:18px; margin-top:36px; }}
.card {{ background:var(--card); border:1px solid var(--line); border-radius:16px; padding:22px; }}
.card h4 {{ margin:10px 0 6px; font-size:17px; }} .card p {{ margin:0; color:var(--muted); font-size:14.5px; }}
.card .ic {{ width:34px; height:34px; border-radius:10px; display:grid; place-items:center; background:rgba(45,212,191,.12); color:var(--teal); font-size:18px; }}
.pillars {{ display:grid; grid-template-columns:repeat(3,1fr); gap:18px; margin-top:36px; }}
.pillars .card {{ background:linear-gradient(180deg, rgba(45,212,191,.07), transparent 60%), var(--card); }}
.feature {{ display:grid; grid-template-columns: 5fr 7fr; gap:52px; align-items:center; padding:64px 0; }}
.feature.flip .copy {{ order:2; }}
.shot {{ margin:0; border-radius:16px; overflow:hidden; border:1px solid var(--line); box-shadow:0 30px 80px -24px rgba(0,0,0,.75); background:var(--bg2); }}
.shot img {{ display:block; width:100%; }}
ul.ticks {{ list-style:none; padding:0; margin:0; }}
ul.ticks li {{ position:relative; padding-left:28px; margin:10px 0; color:#cdd8e3; font-size:15px; }}
ul.ticks li::before {{ content:""; position:absolute; left:0; top:7px; width:16px; height:16px; border-radius:50%; background:rgba(45,212,191,.16) url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'%3E%3Cpath d='M4.5 8.2l2.3 2.3 4.7-5' fill='none' stroke='%232dd4bf' stroke-width='1.8' stroke-linecap='round' stroke-linejoin='round'/%3E%3C/svg%3E") center/12px no-repeat; }}
kbd {{ font:12px ui-monospace, SFMono-Regular, Menlo, monospace; padding:1px 6px; border-radius:5px; border:1px solid var(--line); border-bottom-width:2px; background:#0e1720; color:var(--fg); }}
code {{ font:13px ui-monospace, SFMono-Regular, Menlo, monospace; color:#5eead4; background:rgba(45,212,191,.08); padding:1px 5px; border-radius:5px; }}
.flow {{ display:grid; grid-template-columns:repeat(4,1fr); gap:14px; margin-top:34px; counter-reset:s; }}
.flow .card {{ position:relative; }} .flow .card::before {{ counter-increment:s; content:counter(s); position:absolute; top:-12px; left:18px; width:26px; height:26px; border-radius:50%; background:var(--teal); color:#062a26; font-weight:700; display:grid; place-items:center; font-size:13px; }}
.trust {{ display:grid; grid-template-columns:repeat(4,1fr); gap:16px; margin-top:34px; }}
.pets {{ display:flex; gap:14px; justify-content:center; flex-wrap:wrap; margin:28px 0 10px; }}
.pets img {{ width:86px; height:86px; border-radius:20px; transition:transform .2s; }} .pets img:hover {{ transform:translateY(-4px) rotate(-3deg); }}
.split {{ display:grid; grid-template-columns:1fr 1fr; gap:40px; align-items:center; }}
table.cmp {{ width:100%; border-collapse:collapse; margin-top:26px; font-size:14.5px; }}
table.cmp th, table.cmp td {{ text-align:left; padding:12px 14px; border-bottom:1px solid var(--line); }}
table.cmp th {{ color:var(--subtle); font-weight:600; font-size:12.5px; text-transform:uppercase; letter-spacing:1px; }}
table.cmp td:first-child {{ color:#cdd8e3; }} table.cmp td.y {{ color:var(--teal); font-weight:600; }} table.cmp td.n {{ color:var(--subtle); }}
.roadmap {{ display:grid; grid-template-columns:repeat(5,1fr); gap:12px; margin-top:30px; }}
.roadmap .card {{ padding:16px; }} .roadmap .card b {{ display:block; font-size:14.5px; }} .roadmap .card span {{ color:var(--muted); font-size:13px; }}
.ask {{ text-align:center; padding:96px 0 110px; background:radial-gradient(700px 320px at 50% 0%, rgba(45,212,191,.16), transparent 70%); border-top:1px solid var(--line); }}
.ask ol {{ text-align:left; max-width:640px; margin:26px auto 30px; color:#cdd8e3; }}
.ask ol li {{ margin:10px 0; }}
footer {{ color:var(--subtle); font-size:13px; text-align:center; padding:26px 0 40px; border-top:1px solid var(--line); }}
.note {{ color:var(--subtle); font-size:13px; margin-top:14px; }}
@media (max-width: 900px) {{ .feature, .split {{ grid-template-columns:1fr; gap:26px; }} .feature.flip .copy {{ order:0; }} .pains, .pillars, .trust, .flow, .roadmap {{ grid-template-columns:1fr 1fr; }} nav .links {{ display:none; }} }}
</style></head>
<body>
<nav><div class="wrap"><img src="{owl_uri}" alt="" /><b>Dispatch</b>
  <div class="links"><a href="#why">Why</a><a href="#features">Features</a><a href="#flow">How it works</a><a href="#trust">Trust</a><a href="#next">Next</a></div></div></nav>

<header class="hero"><div class="wrap">
  <img class="mark" src="{owl_uri}" alt="Dispatch owl" />
  <p><span class="pill">Internal preview · built at Equal</span></p>
  <h1>One home for your <em>agents</em> and the work that waits on you</h1>
  <p class="sub">Dispatch runs and watches every coding agent we use, pulls the client emails and Slack threads that need an answer into one list, and hands any of them to an agent in one click.</p>
  <div class="cta"><a class="btn primary" href="#ask">Pilot it this week</a><a class="btn ghost" href="#features">See what it does</a></div>
  <div class="frame"><img src="{img('inbox')}" alt="Dispatch Inbox" /></div>
</div></header>

<section class="block" id="why"><div class="wrap center">
  <p class="eyebrow">The problem</p>
  <h2>Our agents got fast. Our workflow around them did not.</h2>
  <p class="lead">We now run several agents at once, across jcode, Claude Code and Codex. The bottleneck has moved from doing the work to <b>noticing, routing and following up</b> on it.</p>
  <div class="pains">
    <div class="card"><div class="ic">⌁</div><h4>Agents scattered across terminals</h4><p>Which one is still working? Which one has been waiting on a yes for an hour? You find out by tab-hopping.</p></div>
    <div class="card"><div class="ic">✉</div><h4>Client asks buried in Gmail and Slack</h4><p>Escalations arrive as long email threads. Turning one into agent work means copying, pasting and re-explaining.</p></div>
    <div class="card"><div class="ic">◔</div><h4>No shared picture</h4><p>Plans live inside each session, spend lives in log files, and "what's left for me" lives in your head.</p></div>
  </div>
</div></section>

<section class="block"><div class="wrap center">
  <p class="eyebrow">What Dispatch is</p>
  <h2>Run, route and follow up, in one place</h2>
  <div class="pillars">
    <div class="card"><div class="ic">▶</div><h4>Run &amp; watch every agent</h4><p>All sessions and runtimes in one list, with live state, plans, changes and spend.</p></div>
    <div class="card"><div class="ic">⇢</div><h4>Route real work to them</h4><p>An Inbox of only what waits on you, and one click to hand any thread to the right agent.</p></div>
    <div class="card"><div class="ic">✓</div><h4>Follow up without chasing</h4><p>One task list across agents and inboxes, and an assistant that knows the page you are on.</p></div>
  </div>
</div></section>

<div id="features" class="wrap">{features}</div>

<section class="block" id="flow"><div class="wrap center">
  <p class="eyebrow">How it works</p>
  <h2>From "email from a client" to "agent on it" in under a minute</h2>
  <div class="flow">
    <div class="card"><h4>It arrives</h4><p>A client escalation lands in Gmail. Dispatch shows it in <i>Waiting on you</i>, in that client's folder.</p></div>
    <div class="card"><h4>You hand it over</h4><p>Press <kbd>h</kbd>. Dispatch suggests the session already working in that client's repo, with the thread as the brief.</p></div>
    <div class="card"><h4>The agent works</h4><p>The email now shows the agent's live status. Its plan becomes tasks; anything it needs from you is flagged.</p></div>
    <div class="card"><h4>You reply, it closes</h4><p>Answer from Gmail and the thread moves to Done by itself. If the client writes back, it returns.</p></div>
  </div>
</div></section>

<section class="block" id="trust"><div class="wrap center">
  <p class="eyebrow">Built to be trusted</p>
  <h2>Your machine, your accounts, your call</h2>
  <div class="trust">
    <div class="card"><h4>Local first</h4><p>A native Mac app with its own server on your machine. Mail and messages are stored in a local database.</p></div>
    <div class="card"><h4>Keys stay in the keychain</h4><p>Gmail and Slack tokens live in the macOS keychain, never in the database or in agent context.</p></div>
    <div class="card"><h4>Nothing runs unasked</h4><p>The assistant proposes; you confirm. Replies are drafts until you press send.</p></div>
    <div class="card"><h4>Auditable</h4><p>Every session keeps its transcript, plan and changes. Roles for admins, operators and viewers.</p></div>
  </div>
</div></section>

<section class="block"><div class="wrap split">
  <div>
    <p class="eyebrow">A little joy</p>
    <h2>Pick your pet</h2>
    <p class="lead">Your pet lives in the corner as the assistant, runs across the screen while an agent works, and becomes your app icon. It eats, reads, meditates and naps, and it never gets in the way of a click.</p>
    <div class="pets">{pets}</div>
    <p class="note">Owl, cat, fox, panda, penguin, bunny and shiba. Drawn in code, crisp at every size.</p>
  </div>
  <figure class="shot"><img loading="lazy" src="{img('prefs-pets')}" alt="Choosing a pet in Preferences" /></figure>
</div></section>

<section class="block"><div class="wrap center">
  <p class="eyebrow">Where it fits</p>
  <h2>Not another agent. The place our agents live.</h2>
  <p class="lead">Coding tools are getting great at running one agent well. Dispatch sits one level up: it works with the agents we already use, and connects them to the inbox where the work comes from.</p>
  <table class="cmp"><thead><tr><th></th><th>A single agent app</th><th>Dispatch</th></tr></thead><tbody>
    <tr><td>Runs jcode, Claude Code, Codex and terminals together</td><td class="n">Usually its own agent</td><td class="y">Yes</td></tr>
    <tr><td>Shows what is waiting on you, across every agent</td><td class="n">Per session</td><td class="y">One list</td></tr>
    <tr><td>Gmail and Slack, filtered to what needs a reply</td><td class="n">No</td><td class="y">Yes</td></tr>
    <tr><td>Hand an email to an agent, then follow it from the email</td><td class="n">Copy and paste</td><td class="y">One click</td></tr>
  </tbody></table>
</div></section>

<section class="block" id="next"><div class="wrap center">
  <p class="eyebrow">What's next</p>
  <h2>On the roadmap</h2>
  <div class="roadmap">
    <div class="card"><b>Fleet view</b><span>Every agent's progress at a glance</span></div>
    <div class="card"><b>Scheduled prompts</b><span>Daily checks and reports that run themselves</span></div>
    <div class="card"><b>Mobile</b><span>Approve and unblock agents from your phone</span></div>
    <div class="card"><b>Auto-update</b><span>New versions, installed quietly</span></div>
    <div class="card"><b>More sources</b><span>Jira, Linear, GitHub in the same Inbox</span></div>
  </div>
</div></section>

<section class="ask" id="ask"><div class="wrap">
  <img src="{owl_uri}" alt="" style="width:72px;height:72px" />
  <h2>The ask</h2>
  <p class="lead" style="max-width:640px;margin:0 auto">Dispatch works today on our machines. To learn where it helps most, we would like to run a short internal pilot.</p>
  <ol>
    <li><b>Pilot users:</b> two or three people who run agents daily and live in client email, for two weeks.</li>
    <li><b>Slack app scopes:</b> approve <code>files:read</code> and <code>reactions:write</code>, so images and reactions work in the Inbox.</li>
    <li><b>A decision at the end:</b> keep it internal, roll it out to the team, or explore it as a product.</li>
  </ol>
  <a class="btn primary" href="mailto:bhargava@equal.in?subject=Dispatch%20pilot">Join the pilot</a>
</div></section>

<footer>Dispatch · internal preview · screenshots use a fictional company (Northwind Labs), not real data.</footer>
</body></html>'''
out = pathlib.Path.home() / 'Data/Projects/jcode-manager/docs/pitch/dispatch.html'
out.write_text(page)
print(out, round(len(page) / 1024), 'KB')
