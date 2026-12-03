import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Chip, Input, MarkdownView, Modal, Spinner, UIcon, cx } from '@equal-work/ui';
import { tokenStore } from '../lib/api';
import { liveVoice } from '../lib/useVoice';
import { apiBase, socketBase } from '../lib/server';
import { Player, startMic, type Mic } from './audio';
import { ContextMap, type GraphEdge, type GraphNode } from './ContextMap';
import { HistoryDrawer, RecentTranscript, recentSession, useHistoryList } from './History';
import { OrgTree, type OrgUnit } from './OrgTree';
import { CommsView, type Comms } from './CommsView';
import { KnowledgeView, type DocRow } from './KnowledgeView';

type Status = 'idle' | 'connecting' | 'ready' | 'reconnecting' | 'error';

interface Hit {
  id: string;
  kind: string;
  title: string;
  lang: string;
  source: string;
  date: string;
  authority: number;
  snippet: string;
}

interface VoiceAction {
  id: string;
  kind: string;
  readback: string;
  status: 'pending' | 'done' | 'cancelled' | 'failed' | 'awaiting_approval' | 'rejected';
  result: string;
  createdAt: string;
  requestedBy?: string;
  approver?: string;
}

type Entry =
  | {
      key: string;
      kind: 'you' | 'agent';
      text: string;
      lang?: string;
      sources?: Hit[];
    }
  | {
      key: string;
      kind: 'tool';
      id: string;
      name: string;
      args: Record<string, unknown>;
      result?: Record<string, unknown>;
      ms?: number;
    }
  | { key: string; kind: 'action'; id: string }
  | { key: string; kind: 'note'; text: string };

// The page can be remounted by its parent (auth blip, layout switch); the transcript must outlive that.
const kept: { token: string | null; entries: Entry[] } = { token: null, entries: [] };

const IDLE_STOP_MS = 60_000;
const SPEECH_RMS = 0.02;

export type Pack = 'software' | 'factory' | 'field_service';

interface VoiceConfig {
  hasKey: boolean;
  keyHint: string;
  fromEnv: boolean;
  model: string;
  voice: string;
  pack: Pack | '';
  packs: { id: Pack; name: string }[] | null;
  approvals?: boolean;
  maskPersonal?: boolean;
}

export const PACK_INFO: Record<Pack, { name: string; blurb: string; icon: string; examples: string[] }> = {
  software: {
    name: 'Software company',
    blurb: 'Runbooks, incident policy, PRDs, postmortems, Slack, services, feature flags, Jira, on-call and customer accounts.',
    icon: 'solar:code-square-linear',
    examples: [
      'Payments ka error rate 1.6% hai, incident declare karun?',
      'checkout_v2 flag abhi kitne percent pe hai?',
      'checkout_v2 flag off kar do.',
      'Freeze chal raha hai, payments pe hotfix deploy kar sakta hoon?',
      'Zenith Health account-oda escalation enna status?',
      'Yaad rakhna: pool waits 20 se upar ho to pehle checkout_v2 off karo.',
      'Is incident ka postmortem draft agent se banwa do.',
      'Aaj ka report bana do.',
    ],
  },
  factory: {
    name: 'Factory / plant',
    blurb: 'Equipment manuals, safety circulars, SOPs, shift chats, assets, spare parts, work orders and fault logs.',
    icon: 'solar:widget-5-linear',
    examples: [
      'P-3 pump ka bearing 78 degree pe hai, chalu rakhun ya band karun?',
      'Bearing 6205 store mein kitne hain?',
      'P-3 ke liye bearing replace ka work order bana do, high priority.',
      'C-2 gearbox-la oil leak aagudhu, enna pannanum?',
      'Pump alignment kaun jaanta hai?',
      'Aaj ki shift report bana do.',
    ],
  },
  field_service: {
    name: 'Field service',
    blurb: 'Service bulletins, warranty policy, technician chats, van and depot stock, tickets and customer CRM.',
    icon: 'solar:delivery-linear',
    examples: [
      'CX18 AC-la E4 error varudhu, enna pannanum?',
      'Warranty mein gas top-up free hai kya?',
      'SNS-T1 sensor van-la irukka?',
      'Lakshmi customer-oda CRM-la visit note update pannu.',
      'Aaj ki report bana do.',
    ],
  },
};

const SYSTEM_LABELS: Record<
  Pack,
  {
    assets: string;
    stock: string;
    workOrders: string;
    tickets: string;
    faults: string;
    customers: string;
  }
> = {
  software: {
    assets: 'Services',
    stock: 'Feature flags',
    workOrders: 'Incidents',
    tickets: 'Jira issues',
    faults: 'Pages',
    customers: 'Accounts',
  },
  factory: {
    assets: 'Assets',
    stock: 'Spare parts',
    workOrders: 'Work orders',
    tickets: 'Tickets',
    faults: 'Fault log',
    customers: 'Customers',
  },
  field_service: {
    assets: 'Assets',
    stock: 'Van and depot stock',
    workOrders: 'Work orders',
    tickets: 'Tickets',
    faults: 'Fault log',
    customers: 'Customers (CRM)',
  },
};

interface Person {
  id: string;
  name: string;
  role: string;
  lang: string;
  focus: string;
  about: string;
}

interface Profile {
  person: Person;
  languages: { key: string; count: number }[] | null;
  topics: { key: string; count: number }[] | null;
  recent: { text: string; createdAt: string }[] | null;
  turns: number;
}

interface Briefing {
  degraded: { id: string; name: string; status: string; notes: string }[] | null;
  lowStock:
    | {
        sku: string;
        name: string;
        qty: number;
        unit: string;
        location: string;
      }[]
    | null;
  open: Rec[] | null;
  pending: VoiceAction[] | null;
  recurring:
    | {
        key: string;
        count: number;
        ids: string[];
        first: string;
        last: string;
        open: boolean;
        note: string;
      }[]
    | null;
  learned:
    | {
        id: string;
        kind: string;
        title: string;
        body: string;
        updatedAt: string;
      }[]
    | null;
}

interface FieldState {
  pack?: Pack | '';
  assets: { id: string; name: string; location: string; status: string }[] | null;
  inventory:
    | {
        sku: string;
        org: string;
        name: string;
        location: string;
        qty: number;
        unit: string;
        reorderAt: number;
      }[]
    | null;
  workOrders: Rec[] | null;
  tickets: Rec[] | null;
  faults: Rec[] | null;
  customers:
    | {
        id: string;
        name: string;
        city: string;
        product: string;
        warrantyUntil: string;
        lastVisit: string;
        notes: string;
      }[]
    | null;
  actions: VoiceAction[] | null;
}
interface Rec {
  id: string;
  org: string;
  assetId?: string;
  code?: string;
  title: string;
  priority: string;
  status: string;
  createdAt: string;
}

interface Metrics {
  turns: number;
  p50FirstAudioMs: number;
  p90FirstAudioMs: number;
  avgToolMs: number;
  actionsDone: number;
  actionsTotal: number;
  inTokens: number;
  outTokens: number;
  languages: string[] | null;
}

export async function call<T>(path: string, init?: RequestInit): Promise<T> {
  const token = tokenStore.get();
  const res = await fetch(`${apiBase()}${path}`, {
    ...init,
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(init?.headers ?? {}),
    },
  });
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`);
  return res.json() as Promise<T>;
}

const TOOL_LABEL: Record<string, string> = {
  search_knowledge: 'Searched knowledge',
  check_stock: 'Checked stock',
  find_customer: 'Looked up CRM',
  check_service: 'Checked service',
  propose_action: 'Prepared action',
  confirm_action: 'Executed action',
  cancel_action: 'Cancelled action',
  find_expert: 'Found experts',
  shift_report: 'Built shift report',
  whats_going_on: 'Checked what’s going on',
};

const LANG: Record<string, string> = {
  en: 'English',
  hi: 'Hindi',
  ta: 'Tamil',
  'hi-en': 'Hinglish',
  'ta-en': 'Tanglish',
};

let seq = 0;
const nextKey = () => `e${++seq}`;

export type VoiceTab = 'talk' | 'org' | 'people' | 'knowledge' | 'map' | 'briefing' | 'understood' | 'systems' | 'metrics' | 'report';
type Panel = Exclude<VoiceTab, 'talk' | 'org' | 'people' | 'knowledge' | 'map'>;
const FULL: VoiceTab[] = ['org', 'people', 'knowledge', 'map'];
const PANELS: Panel[] = ['briefing', 'understood', 'systems', 'metrics', 'report'];

const RAIL: { tab: VoiceTab; label: string; icon: string }[] = [
  { tab: 'talk', label: 'Talk', icon: 'solar:microphone-3-linear' },
  { tab: 'org', label: 'Organisation', icon: 'solar:buildings-2-linear' },
  { tab: 'people', label: 'People & comms', icon: 'solar:chat-round-line-linear' },
  { tab: 'knowledge', label: 'Knowledge', icon: 'solar:library-linear' },
  { tab: 'map', label: 'Context map', icon: 'solar:share-circle-linear' },
  { tab: 'briefing', label: 'Briefing', icon: 'solar:radar-2-linear' },
  { tab: 'understood', label: 'Understood', icon: 'solar:eye-linear' },
  { tab: 'systems', label: 'Systems', icon: 'solar:database-linear' },
  { tab: 'metrics', label: 'Metrics', icon: 'solar:chart-2-linear' },
  { tab: 'report', label: 'Shift report', icon: 'solar:document-text-linear' },
];

export function VoiceRail({ tab, onTab }: { tab: VoiceTab; onTab: (t: VoiceTab) => void }) {
  return (
    <nav aria-label="Voice" className="min-h-0 flex-1 overflow-y-auto px-2 pb-2 pt-1" data-testid="voice-rail">
      <p className="px-2 pb-2 pt-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">Voice</p>
      {RAIL.map((r) => (
        <button
          key={r.tab}
          type="button"
          onClick={() => onTab(r.tab)}
          className={cx(
            'flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[13px] transition-colors',
            tab === r.tab ? 'bg-brand-500/10 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg',
          )}
        >
          <UIcon name={r.icon} size={15} aria-hidden />
          <span className="min-w-0 flex-1 truncate">{r.label}</span>
        </button>
      ))}
    </nav>
  );
}

export function TalkPage({ embedded, tab: railTab = 'talk', onTab }: { embedded?: boolean; tab?: VoiceTab; onTab?: (t: VoiceTab) => void } = {}) {
  const qc = useQueryClient();
  const config = useQuery({
    queryKey: ['voice-config'],
    queryFn: () => call<VoiceConfig>('/api/v1/voice/config'),
    refetchOnWindowFocus: false,
  });
  const pack = (config.data?.pack || '') as Pack | '';
  const field = useQuery({
    queryKey: ['field-state'],
    queryFn: () => call<FieldState>('/api/v1/field/state'),
    refetchInterval: 15_000,
  });
  const metrics = useQuery({
    queryKey: ['voice-metrics'],
    queryFn: () => call<Metrics>('/api/v1/voice/metrics'),
  });

  const [status, setStatus] = useState<Status>('idle');
  const [error, setError] = useState('');
  const [entries, setEntries] = useState<Entry[]>(() => (kept.token === tokenStore.get() ? kept.entries : []));
  useEffect(() => {
    kept.token = tokenStore.get();
    kept.entries = entries;
  }, [entries]);
  const [actions, setActions] = useState<Record<string, VoiceAction>>({});
  const [speaking, setSpeaking] = useState(false);
  const [level, setLevel] = useState(0);
  const [latency, setLatency] = useState<{
    firstAudioMs?: number;
    toolMs?: number;
  } | null>(null);
  const [latHist, setLatHist] = useState<number[]>([]);
  const [thinking, setThinking] = useState(false);
  const turnHits = useRef<Hit[]>([]);
  const queued = useRef<string | null>(null);
  const [lastHits, setLastHits] = useState<Hit[]>([]);
  const [lastYou, setLastYou] = useState<{
    text: string;
    lang?: string;
  } | null>(null);
  const [turnTools, setTurnTools] = useState<{ name: string; args: Record<string, unknown>; ms?: number }[]>([]);
  const [tab, setTab] = useState<Panel>('briefing');
  const people = useQuery({
    queryKey: ['voice-people', pack],
    queryFn: () => call<{ people: Person[] | null }>('/api/v1/voice/people'),
    enabled: !!pack,
  });
  const [personId, setPersonId] = useState(() => {
    try {
      return localStorage.getItem('voice-person') ?? '';
    } catch {
      return '';
    }
  });
  const peopleList = people.data?.people ?? [];
  const person = peopleList.find((p) => p.id === personId) ?? peopleList[0];
  const choosePerson = (id: string) => {
    setPersonId(id);
    try {
      localStorage.setItem('voice-person', id);
    } catch {
      // storage blocked
    }
  };
  const briefing = useQuery({
    queryKey: ['voice-briefing', pack, person?.id],
    queryFn: () => call<{ briefing: Briefing; profile?: Profile; messages?: { id: string; from: string; text: string; at: string; channel: string }[] | null; approvals?: VoiceAction[] | null }>(`/api/v1/voice/briefing?person=${encodeURIComponent(person?.id ?? '')}`),
    enabled: !!pack,
    refetchInterval: 20_000,
  });
  const [reportTick, setReportTick] = useState(0);
  const [noisy, setNoisy] = useState(() => {
    try {
      return localStorage.getItem('voice-noisy') === '1';
    } catch {
      return false;
    }
  });
  useEffect(() => {
    if (railTab !== 'talk' && !FULL.includes(railTab)) setTab(railTab as Panel);
  }, [railTab]);
  const graph = useQuery({
    queryKey: ['voice-graph', pack],
    queryFn: () => call<{ nodes: GraphNode[] | null; edges: GraphEdge[] | null }>('/api/v1/voice/graph'),
    enabled: !!pack,
  });
  const org = useQuery({
    queryKey: ['voice-org', pack],
    queryFn: () => call<{ units: OrgUnit[] | null }>('/api/v1/voice/org'),
    enabled: !!pack,
    refetchInterval: 20_000,
  });
  const comms = useQuery({ queryKey: ['voice-comms', pack], queryFn: () => call<Comms>('/api/v1/voice/comms'), enabled: !!pack, refetchInterval: 30_000 });
  const docs = useQuery({ queryKey: ['voice-docs', pack], queryFn: () => call<{ docs: DocRow[] | null }>('/api/v1/voice/docs'), enabled: !!pack && railTab === 'knowledge' });
  const evalRun = useQuery({
    queryKey: ['voice-eval', pack],
    queryFn: () => call<EvalSummary>('/api/v1/voice/eval'),
    enabled: !!pack,
  });
  const pickTab = useCallback(
    (t: Panel) => {
      setTab(t);
      onTab?.(t);
    },
    [onTab],
  );
  const panel =
    tab === 'briefing' ? (
      <BriefingView
        data={briefing.data}
        pack={pack || 'software'}
        onDecide={async (id, approve) => {
          await call(`/api/v1/field/actions/${id}/${approve ? 'approve' : 'reject'}?person=${encodeURIComponent(person?.id ?? '')}`, { method: 'POST' });
          refreshSystems();
        }}
      />
    ) : tab === 'understood' ? <Understood you={lastYou} tools={turnTools} hits={lastHits} onMap={onTab ? () => onTab('map') : undefined} /> : tab === 'systems' ? <Systems state={field.data} pack={pack || 'software'} /> : tab === 'metrics' ? <MetricsView m={metrics.data} history={latHist} ev={evalRun.data} /> : <ReportView tick={reportTick} />;
  const [settings, setSettings] = useState(false);
  const [typed, setTyped] = useState('');

  const ws = useRef<WebSocket | null>(null);
  const mic = useRef<Mic | null>(null);
  const player = useRef(new Player());
  const scroller = useRef<HTMLDivElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const turnReset = useRef(true);

  useEffect(() => {
    player.current.onSpeaking = setSpeaking;
    return () => player.current.close();
  }, []);

  useEffect(() => {
    scroller.current?.scrollTo({
      top: scroller.current.scrollHeight,
      behavior: 'smooth',
    });
  }, [entries]);

  const appendText = useCallback((kind: 'you' | 'agent', text: string, lang?: string) => {
    setEntries((prev) => {
      const last = prev[prev.length - 1];
      if (last && last.kind === kind) return [...prev.slice(0, -1), { ...last, text: last.text + text, lang: lang || last.lang }];
      return [...prev, { key: nextKey(), kind, text: text.trimStart(), lang }];
    });
  }, []);

  const refreshSystems = useCallback(() => {
    void qc.invalidateQueries({ queryKey: ['field-state'] });
    void qc.invalidateQueries({ queryKey: ['voice-briefing'] });
    void qc.invalidateQueries({ queryKey: ['voice-graph'] });
    void qc.invalidateQueries({ queryKey: ['voice-org'] });
    void qc.invalidateQueries({ queryKey: ['voice-comms'] });
    void qc.invalidateQueries({ queryKey: ['voice-metrics'] });
  }, [qc]);

  const lastActive = useRef(Date.now());

  const stop = useCallback(() => {
    mic.current?.stop();
    mic.current = null;
    ws.current?.close();
    ws.current = null;
    player.current.stop();
    setStatus('idle');
    setLevel(0);
  }, []);

  const onMessage = useCallback(
    (ev: MessageEvent) => {
      lastActive.current = Date.now();
      if (ev.data instanceof ArrayBuffer) {
        player.current.play(ev.data);
        return;
      }
      const m = JSON.parse(ev.data as string);
      switch (m.type) {
        case 'status':
          setStatus(m.state === 'ready' ? 'ready' : m.state === 'error' ? 'error' : m.state);
          if (m.state === 'error') setError(m.message ?? 'Connection failed');
          if (m.state === 'ready' && queued.current) {
            const text = queued.current;
            queued.current = null;
            sendText(text);
          }
          break;
        case 'you':
          if (turnReset.current) {
            turnReset.current = false;
            setTurnTools([]);
            setLastYou({ text: '', lang: m.lang });
          }
          setLastYou((p) => ({
            text: (p?.text ?? '') + m.text,
            lang: m.lang || p?.lang,
          }));
          appendText('you', m.text, m.lang);
          setThinking(true);
          break;
        case 'agent':
          setThinking(false);
          appendText('agent', m.text);
          break;
        case 'interrupted':
          player.current.stop();
          setEntries((prev) => [...prev, { key: nextKey(), kind: 'note', text: 'Interrupted' }]);
          break;
        case 'first_audio':
          setThinking(false);
          setLatency((l) => ({ ...l, firstAudioMs: m.ms }));
          break;
        case 'turn': {
          turnReset.current = true;
          setThinking(false);
          void qc.invalidateQueries({ queryKey: ['voice-briefing'] });
          const hits = turnHits.current;
          turnHits.current = [];
          if (hits.length) {
            setEntries((prev) => {
              const i = prev.map((e) => e.kind).lastIndexOf('agent');
              return i < 0 ? prev : prev.map((e, j) => (j === i && e.kind === 'agent' ? { ...e, sources: hits.slice(0, 3) } : e));
            });
          }
          if (m.firstAudioMs) {
            setLatency({ firstAudioMs: m.firstAudioMs, toolMs: m.toolMs });
            setLatHist((h) => [...h.slice(-19), m.firstAudioMs]);
          }
          void qc.invalidateQueries({ queryKey: ['voice-metrics'] });
          break;
        }
        case 'tool':
          if (m.phase === 'start') {
            setEntries((prev) => [
              ...prev,
              {
                key: nextKey(),
                kind: 'tool',
                id: m.id,
                name: m.name,
                args: m.args ?? {},
              },
            ]);
            setTurnTools((t) => [...t, { name: m.name, args: m.args ?? {} }]);
          } else {
            setEntries((prev) => prev.map((e) => (e.kind === 'tool' && e.id === m.id ? { ...e, result: m.result, ms: m.ms } : e)));
            setTurnTools((t) => t.map((x) => (x.name === m.name && x.ms === undefined ? { ...x, ms: m.ms } : x)));
            if (m.name === 'search_knowledge') {
              const hits = (m.result?.results as Hit[]) ?? [];
              setLastHits(hits);
              turnHits.current = hits;
            }
            if (m.name !== 'search_knowledge') refreshSystems();
          }
          break;
        case 'action':
          setActions((a) => ({ ...a, [m.action.id]: m.action }));
          setEntries((prev) => (prev.some((e) => e.kind === 'action' && e.id === m.action.id) ? prev : [...prev, { key: nextKey(), kind: 'action', id: m.action.id }]));
          refreshSystems();
          break;
        case 'report':
          setReportTick((t) => t + 1);
          pickTab('report');
          break;
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [appendText, qc, refreshSystems, pickTab],
  );

  const start = useCallback(async () => {
    if (ws.current && ws.current.readyState <= WebSocket.OPEN) return;
    setError('');
    lastActive.current = Date.now();
    setStatus('connecting');
    player.current.unlock();
    const token = tokenStore.get();
    const params = new URLSearchParams();
    if (token) params.set('token', token);
    if (noisy) params.set('noisy', '1');
    if (person) params.set('person', person.id);
    const socket = new WebSocket(`${socketBase()}/ws/voice?${params}`);
    socket.binaryType = 'arraybuffer';
    ws.current = socket;
    socket.onmessage = (ev) => ws.current === socket && onMessage(ev);
    socket.onclose = () => {
      if (ws.current === socket) {
        mic.current?.stop();
        mic.current = null;
        ws.current = null;
        setStatus((s) => (s === 'error' ? s : 'idle'));
      }
    };
    socket.onopen = async () => {
      try {
        const opened = await startMic(
          (pcm) => socket.readyState === WebSocket.OPEN && socket.send(pcm),
          (rms) => (rms > SPEECH_RMS && (lastActive.current = Date.now()), setLevel(rms)),
        );
        if (ws.current !== socket) return opened.stop();
        mic.current = opened;
      } catch (e) {
        setError(`Microphone: ${(e as Error).message}`);
        setStatus('error');
        socket.close();
      }
    };
  }, [onMessage, noisy, person]);

  useEffect(() => {
    const hide = () => document.hidden && stop();
    document.addEventListener('visibilitychange', hide);
    const idle = window.setInterval(() => ws.current && Date.now() - lastActive.current > IDLE_STOP_MS && stop(), 5000);
    return () => {
      document.removeEventListener('visibilitychange', hide);
      window.clearInterval(idle);
      stop();
    };
  }, [stop]);

  function send(msg: object) {
    return ws.current?.readyState === WebSocket.OPEN && ws.current.send(JSON.stringify(msg));
  }
  function sendText(text: string) {
    send({ type: 'text', text });
    appendText('you', text);
    turnReset.current = false;
    setTurnTools([]);
    setLastHits([]);
    setLastYou({ text });
    setThinking(true);
  }
  const ask = (text: string) => {
    if (status === 'ready' || status === 'reconnecting') sendText(text);
    else if (status === 'connecting') queued.current = text;
    else if (config.data?.hasKey && pack) {
      queued.current = text;
      void start();
    } else setTyped(text);
  };

  const sendPhoto = async (file: File) => {
    const img = await createImageBitmap(file);
    const scale = Math.min(1, 1024 / Math.max(img.width, img.height));
    const canvas = document.createElement('canvas');
    canvas.width = Math.round(img.width * scale);
    canvas.height = Math.round(img.height * scale);
    canvas.getContext('2d')!.drawImage(img, 0, 0, canvas.width, canvas.height);
    const data = canvas.toDataURL('image/jpeg', 0.8);
    send({ type: 'image', data });
    send({
      type: 'text',
      text: 'I am showing you a photo from my camera. Read any code, model or reading on it and help me.',
    });
    setEntries((prev) => [...prev, { key: nextKey(), kind: 'note', text: 'Photo sent' }]);
  };

  const live = status === 'ready' || status === 'reconnecting';
  const history = useHistoryList();
  const [historyOpen, setHistoryOpen] = useState(false);
  const recent = recentSession(history.sessions);
  const sessionOpen = status !== 'idle' && status !== 'error';
  useEffect(() => {
    if (!sessionOpen) return;
    liveVoice.open += 1;
    return () => void (liveVoice.open -= 1);
  }, [sessionOpen]);
  const answerPath = [...lastHits.flatMap((h) => [`doc:${h.id}`, `rec:${h.id}`]), ...Object.keys(actions).map((id) => `act:${id}`)];
  const pending = Object.values(actions).filter((a) => a.status === 'pending');

  const phase: Phase = status === 'connecting' || status === 'reconnecting' ? 'connecting' : !live ? 'idle' : speaking ? 'speaking' : thinking ? 'thinking' : 'listening';
  const canStart = !!config.data?.hasKey && !!pack;

  return (
    <div className={cx('flex flex-col text-fg', embedded ? 'min-h-0 flex-1' : 'h-[100dvh] bg-bg')}>
      {historyOpen && <HistoryDrawer onClose={() => setHistoryOpen(false)} />}
      <header className="flex items-center gap-2.5 border-b border-border/60 px-4 py-2.5">
        <button
          type="button"
          onClick={() => setSettings(true)}
          className="flex min-w-0 items-center gap-2.5 rounded-lg py-0.5 pl-0.5 pr-2 text-left hover:bg-bg-muted"
          title="Change organisation, key or voice"
        >
          <div className="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-gradient-to-br from-brand-400 to-brand-600 text-white shadow-sm">
            <UIcon name={pack ? PACK_INFO[pack].icon : 'solar:soundwave-bold'} size={17} aria-hidden />
          </div>
          <div className="min-w-0">
            <p className="truncate text-[14px] font-semibold leading-tight">{pack ? PACK_INFO[pack].name : 'Voice'}</p>
            <p className="truncate text-[11.5px] text-fg-subtle">{config.data?.model ?? '…'}</p>
          </div>
        </button>
        <StatusPill phase={phase} error={status === 'error'} />
        <div className="flex-1" />
        {peopleList.length > 0 && (
          <label className="flex min-w-0 items-center gap-1.5 rounded-full border border-border/70 py-0.5 pl-1 pr-2 text-[12px]" title={live ? 'Applies on the next start' : 'Who is speaking: answers are tailored to their role and history'}>
            <span className="grid h-6 w-6 shrink-0 place-items-center rounded-full bg-brand-500/15 text-[11px] font-semibold text-brand-600 dark:text-brand-300">{person?.name.slice(0, 1)}</span>
            <select
              value={person?.id ?? ''}
              onChange={(e) => choosePerson(e.target.value)}
              aria-label="Speaking as"
              className="min-w-0 max-w-[6.5rem] truncate bg-transparent outline-none sm:max-w-[11rem]"
            >
              {peopleList.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} · {p.role}
                </option>
              ))}
            </select>
          </label>
        )}
        {latency?.firstAudioMs !== undefined && (
          <span
            className={cx(
              'hidden items-center gap-1 rounded-full px-2 py-0.5 text-[11.5px] font-medium tabular-nums sm:flex',
              latency.firstAudioMs < 1000 ? 'bg-success/12 text-success' : latency.firstAudioMs < 2000 ? 'bg-warning/15 text-warning' : 'bg-danger/12 text-danger',
            )}
            title="Time from the end of your speech to the first audio of the answer"
          >
            <UIcon name="solar:stopwatch-linear" size={13} aria-hidden />
            <span data-testid="latency">{latency.firstAudioMs} ms</span>
          </span>
        )}
        {!history.missing && (
          <button
            type="button"
            aria-label="History"
            title="Past conversations"
            onClick={() => setHistoryOpen(true)}
            className="grid h-8 w-8 shrink-0 place-items-center rounded-full border border-border/70 hover:bg-bg-muted focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand-500"
          >
            <UIcon name="solar:history-linear" size={16} aria-hidden />
          </button>
        )}
        <button
          type="button"
          aria-pressed={noisy}
          aria-label="Noisy site"
          title={live ? 'Applies on the next start' : 'Needs a louder, longer voice before it treats sound as speech'}
          onClick={() => {
            const n = !noisy;
            setNoisy(n);
            try {
              localStorage.setItem('voice-noisy', n ? '1' : '0');
            } catch {
              // storage blocked
            }
          }}
          className={cx('flex items-center gap-1 rounded-full border px-2.5 py-1 text-[12px]', noisy ? 'border-warning/40 bg-warning/12 text-warning' : 'border-border/70 text-fg-muted hover:bg-bg-muted')}
        >
          <UIcon name="solar:soundwave-linear" size={14} aria-hidden />
          <span className="hidden sm:inline">Noisy site</span>
        </button>
        <button type="button" aria-label="Voice settings" onClick={() => setSettings(true)} className="grid h-8 w-8 place-items-center rounded-lg text-fg-muted hover:bg-bg-muted hover:text-fg">
          <UIcon name="solar:settings-linear" size={18} aria-hidden />
        </button>
      </header>
      {onTab && (
        <nav aria-label="Voice pages" className="flex shrink-0 gap-1 overflow-x-auto border-b border-border/60 px-3 py-1.5 lg:hidden" data-testid="voice-phone-tabs">
          {RAIL.map((r) => (
            <button
              key={r.tab}
              type="button"
              onClick={() => onTab(r.tab)}
              className={cx('flex shrink-0 items-center gap-1 rounded-full px-2.5 py-1 text-[12px]', railTab === r.tab ? 'bg-brand-500/15 text-fg' : 'text-fg-muted')}
            >
              <UIcon name={r.icon} size={13} aria-hidden />
              {r.label}
            </button>
          ))}
        </nav>
      )}

      {error && (
        <div className="flex items-start gap-2 border-b border-danger/30 bg-danger/10 px-4 py-2 text-[13px] text-danger">
          <UIcon name="solar:danger-triangle-linear" size={16} className="mt-0.5 shrink-0" aria-hidden />
          <span className="min-w-0 flex-1">{error}</span>
          <button type="button" className="shrink-0 text-[12px] underline" onClick={() => setError('')}>
            Dismiss
          </button>
        </div>
      )}

      <div className="flex min-h-0 flex-1">
        <main className="flex min-w-0 flex-1 flex-col">
          {railTab === 'map' && <ContextMap graph={graph.data} highlight={answerPath} people={peopleList} personId={person?.id} />}
          {railTab === 'knowledge' && (
            <KnowledgeView
              docs={docs.data ? (docs.data.docs ?? []) : undefined}
              units={(org.data?.units ?? []).map((u) => ({ id: u.id, name: u.name }))}
              by={person?.name}
              upload={async (form) => {
                const token = tokenStore.get();
                const res = await fetch(`${apiBase()}/api/v1/voice/docs`, { method: 'POST', body: form, headers: token ? { Authorization: `Bearer ${token}` } : {} });
                if (!res.ok) return (await res.text()) || `Upload failed (${res.status})`;
                void qc.invalidateQueries({ queryKey: ['voice-docs'] });
                void qc.invalidateQueries({ queryKey: ['voice-org'] });
                void qc.invalidateQueries({ queryKey: ['voice-graph'] });
                return null;
              }}
              remove={async (id) => {
                await call(`/api/v1/voice/docs/${encodeURIComponent(id)}`, { method: 'DELETE' });
                void qc.invalidateQueries({ queryKey: ['voice-docs'] });
                void qc.invalidateQueries({ queryKey: ['voice-org'] });
              }}
            />
          )}
          {railTab === 'people' && (
            <CommsView
              data={comms.data}
              personId={person?.id}
              onSend={async (from, to, text) => {
                await call('/api/v1/voice/messages', { method: 'POST', body: JSON.stringify({ from, to, text }) });
                void qc.invalidateQueries({ queryKey: ['voice-comms'] });
                void qc.invalidateQueries({ queryKey: ['voice-briefing'] });
              }}
            />
          )}
          {railTab === 'org' && <OrgTree units={org.data ? (org.data.units ?? []) : undefined} personId={person?.id} onAsk={(q) => (onTab?.('talk'), ask(q))} />}
          {railTab !== 'talk' && !FULL.includes(railTab) && <div className="min-h-0 flex-1 overflow-y-auto p-4 lg:hidden">{panel}</div>}
          <div ref={scroller} className={cx('min-h-0 flex-1 overflow-y-auto', FULL.includes(railTab) ? 'hidden' : railTab !== 'talk' && 'hidden lg:block')}>
            <div className="mx-auto w-full max-w-3xl space-y-3 px-4 py-5">
              {config.data && !config.data.hasKey && <KeyCard onAdd={() => setSettings(true)} />}
              {entries.length === 0 && recent && !live && <RecentTranscript session={recent} onStart={() => void start()} />}
              {entries.length === 0 && !(recent && !live) &&
                (pack ? <Welcome pack={pack} state={field.data} onAsk={ask} /> : config.data && <PackPicker onPicked={() => void qc.invalidateQueries()} />)}
              {entries.map((e) => (
                <EntryView key={e.key} entry={e} action={e.kind === 'action' ? actions[e.id] : undefined} onConfirm={(id) => send({ type: 'confirm', id })} onCancel={(id) => send({ type: 'cancel', id })} />
              ))}
              {phase === 'thinking' && <ThinkingRow />}
            </div>
          </div>

          <footer className={cx('border-t border-border/60 bg-bg-subtle/40 px-4 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-3', FULL.includes(railTab) && 'hidden')}>
            {pending.length > 0 && (
              <p className="mx-auto mb-2 flex max-w-3xl items-center justify-center gap-1.5 text-[12.5px] text-brand-600 dark:text-brand-300">
                <UIcon name="solar:shield-check-linear" size={14} aria-hidden />
                Nothing changes until you confirm: say “haan / yes / seri”, or tap Confirm.
              </p>
            )}
            <div className="mx-auto flex max-w-3xl items-center gap-4">
              <button
                type="button"
                aria-label="Show the camera a photo"
                title="Show a photo: error code, nameplate, dashboard"
                disabled={!live}
                onClick={() => fileInput.current?.click()}
                className="grid h-11 w-11 shrink-0 place-items-center rounded-full border border-border bg-bg text-fg-muted transition-colors hover:text-fg disabled:opacity-40"
              >
                <UIcon name="solar:camera-linear" size={20} aria-hidden />
              </button>
              <input
                ref={fileInput}
                type="file"
                accept="image/*"
                capture="environment"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) void sendPhoto(f);
                  e.target.value = '';
                }}
              />
              <div className="flex flex-1 flex-col items-center gap-1.5">
                <Orb
                  phase={phase}
                  level={level}
                  disabled={status === 'connecting' || (config.data !== undefined && !canStart && !live)}
                  onClick={() => (live || status === 'connecting' ? stop() : void start())}
                />
                <p className="text-[12px] font-medium text-fg-muted" aria-live="polite">
                  {PHASE_HINT[phase]}
                </p>
              </div>
              <div className="h-11 w-11 shrink-0" />
            </div>
            <form
              className="mx-auto mt-3 flex max-w-3xl items-center gap-2 rounded-full border border-border/70 bg-bg py-1 pl-4 pr-1"
              onSubmit={(e) => {
                e.preventDefault();
                if (!typed.trim()) return;
                ask(typed.trim());
                setTyped('');
              }}
            >
              <UIcon name="solar:keyboard-linear" size={16} className="shrink-0 text-fg-subtle" aria-hidden />
              <input
                value={typed}
                onChange={(e) => setTyped(e.target.value)}
                placeholder={live ? 'Too noisy? Type instead…' : 'Type a question, or tap the mic'}
                aria-label="Type a message"
                className="min-w-0 flex-1 bg-transparent py-1.5 text-[13.5px] outline-none placeholder:text-fg-subtle"
              />
              <button
                type="submit"
                aria-label="Send"
                disabled={!typed.trim() || !canStart}
                className="grid h-8 w-8 shrink-0 place-items-center rounded-full bg-brand-500 text-white transition-opacity disabled:opacity-35"
              >
                <UIcon name="solar:arrow-up-linear" size={16} aria-hidden />
              </button>
            </form>
          </footer>
        </main>

        <aside className={cx('hidden w-[24rem] shrink-0 flex-col border-l border-border/60 bg-bg-subtle/30', (railTab === 'talk' || railTab === 'map' || PANELS.includes(railTab as Panel)) && 'lg:flex')}>
          <div role="tablist" className="flex gap-1 border-b border-border/60 px-2 pt-2">
            {PANELS.map((t) => (
              <button key={t} role="tab" aria-selected={tab === t} type="button" onClick={() => pickTab(t)} className={cx('-mb-px border-b-2 px-2.5 pb-2 text-[13px] font-medium capitalize', tab === t ? 'border-brand-500 text-fg' : 'border-transparent text-fg-muted hover:text-fg')}>
                {t}
              </button>
            ))}
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto p-4">{panel}</div>
        </aside>
      </div>

      <SettingsModal open={settings} onClose={() => setSettings(false)} hint={config.data?.keyHint} fromEnv={config.data?.fromEnv} voice={config.data?.voice} pack={pack} approvals={config.data?.approvals} maskPersonal={config.data?.maskPersonal} onSaved={() => void qc.invalidateQueries()} />
    </div>
  );
}

type Phase = 'idle' | 'connecting' | 'listening' | 'thinking' | 'speaking';

const PHASE_HINT: Record<Phase, string> = {
  idle: 'Tap to talk',
  connecting: 'Connecting…',
  listening: 'Listening · just speak',
  thinking: 'Looking it up…',
  speaking: 'Speaking · talk any time to interrupt',
};

function StatusPill({ phase, error }: { phase: Phase; error: boolean }) {
  const label = error ? 'Error' : phase === 'idle' ? 'Off' : phase[0].toUpperCase() + phase.slice(1);
  const dot = error ? 'bg-danger' : phase === 'idle' ? 'bg-fg-subtle' : phase === 'connecting' ? 'bg-warning' : 'bg-success';
  return (
    <span className={cx('shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-border/70 px-2 py-0.5 text-[11.5px] text-fg-muted', phase === 'idle' && !error ? 'hidden sm:flex' : 'flex')}>
      <span className={cx('h-1.5 w-1.5 rounded-full', dot, phase !== 'idle' && !error && 'animate-pulse')} />
      {label}
    </span>
  );
}

function Orb({ phase, level, disabled, onClick }: { phase: Phase; level: number; disabled: boolean; onClick: () => void }) {
  const live = phase !== 'idle' && phase !== 'connecting';
  const scale = phase === 'listening' ? 1 + Math.min(0.35, level * 3) : 1;
  return (
    <div className="relative grid h-[5.5rem] w-[5.5rem] place-items-center">
      {live && <span className="ew-orb-ring absolute inset-0 rounded-full bg-brand-500/30" style={{ transform: `scale(${scale})` }} />}
      {phase === 'thinking' && <span className="ew-orb-think absolute inset-[-4px] rounded-full border-2 border-transparent border-t-brand-500" />}
      <button
        type="button"
        data-testid="talk-button"
        disabled={disabled}
        onClick={onClick}
        aria-label={live ? 'Stop talking' : 'Start talking'}
        className={cx(
          'relative grid h-[4.75rem] w-[4.75rem] place-items-center rounded-full text-white shadow-elevated transition-transform active:scale-95 disabled:opacity-45',
          live ? 'bg-gradient-to-br from-brand-400 to-brand-700' : 'bg-gradient-to-br from-brand-500 to-brand-600',
        )}
      >
        {phase === 'connecting' ? (
          <Spinner size="lg" label="Connecting" />
        ) : phase === 'speaking' ? (
          <span className="flex h-8 items-center gap-[3px]" aria-hidden>
            {[0, 1, 2, 3, 4].map((i) => (
              <span key={i} className="ew-bar block h-full w-[4px] rounded-full bg-white" style={{ animationDelay: `${i * 0.12}s` }} />
            ))}
          </span>
        ) : (
          <UIcon name={live ? 'solar:stop-bold' : 'solar:microphone-3-bold'} size={live ? 26 : 32} aria-hidden />
        )}
      </button>
    </div>
  );
}

function ThinkingRow() {
  return (
    <div className="flex items-center gap-2 pl-1 text-[12.5px] text-fg-subtle">
      <span className="flex gap-1" aria-hidden>
        {[0, 1, 2].map((i) => (
          <span key={i} className="h-1.5 w-1.5 animate-pulse rounded-full bg-brand-500" style={{ animationDelay: `${i * 0.2}s` }} />
        ))}
      </span>
      Thinking
    </div>
  );
}

function KeyCard({ onAdd }: { onAdd: () => void }) {
  return (
    <div className="flex items-center gap-3 rounded-xl border border-warning/35 bg-warning/[0.08] p-3">
      <div className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-warning/15 text-warning">
        <UIcon name="solar:key-linear" size={18} aria-hidden />
      </div>
      <div className="min-w-0 flex-1">
        <p className="text-[13.5px] font-semibold">Add a Gemini API key to start talking</p>
        <p className="text-[12px] text-fg-muted">Get one free from Google AI Studio. It is stored only in this server’s local database.</p>
      </div>
      <Button size="sm" onClick={onAdd}>
        Add key
      </Button>
    </div>
  );
}

function PackPicker({ onPicked }: { onPicked: () => void }) {
  const [busy, setBusy] = useState<Pack | null>(null);
  const [err, setErr] = useState('');
  const pick = async (id: Pack) => {
    setBusy(id);
    setErr('');
    try {
      await call('/api/v1/voice/config', {
        method: 'PUT',
        body: JSON.stringify({ pack: id }),
      });
      onPicked();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(null);
    }
  };
  return (
    <div className="mx-auto mt-6 max-w-xl space-y-3" data-testid="pack-picker">
      <p className="text-center text-[16px] font-semibold">What kind of organisation is this?</p>
      <p className="text-center text-[13px] text-fg-muted">The assistant loads that organisation’s knowledge, systems and actions. You can change it later in settings.</p>
      <div className="grid gap-2.5">
        {(Object.keys(PACK_INFO) as Pack[]).map((id) => (
          <button
            key={id}
            type="button"
            disabled={busy !== null}
            onClick={() => void pick(id)}
            className="flex items-start gap-3 rounded-xl border border-border/70 bg-bg-subtle/60 p-3.5 text-left transition-colors hover:border-brand-500/60 hover:bg-brand-500/5 disabled:opacity-60"
          >
            <div className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-brand-500/15 text-brand-500">
              {busy === id ? <Spinner size="sm" /> : <UIcon name={PACK_INFO[id].icon} size={18} aria-hidden />}
            </div>
            <div className="min-w-0">
              <p className="text-[14px] font-semibold">{PACK_INFO[id].name}</p>
              <p className="text-[12.5px] text-fg-muted">{PACK_INFO[id].blurb}</p>
            </div>
          </button>
        ))}
      </div>
      {err && <p className="text-center text-[12.5px] text-danger">{err}</p>}
    </div>
  );
}

function Welcome({ pack, state, onAsk }: { pack: Pack; state?: FieldState; onAsk: (text: string) => void }) {
  const info = PACK_INFO[pack];
  const L = SYSTEM_LABELS[pack];
  const counts = [
    [L.assets, state?.assets?.length ?? 0],
    [L.stock, state?.inventory?.length ?? 0],
    [L.tickets, state?.tickets?.length ?? 0],
    [L.customers, state?.customers?.length ?? 0],
  ].filter(([, n]) => (n as number) > 0) as [string, number][];
  return (
    <div className="space-y-4 pt-2">
      <div className="rounded-2xl border border-border/60 bg-gradient-to-br from-brand-500/[0.09] via-transparent to-transparent p-5">
        <p className="text-[18px] font-semibold tracking-tight">Ask anything about your organisation, hands-free.</p>
        <p className="mt-1 text-[13px] text-fg-muted">
          Speak English, Hindi, Tamil or a mix. Answers come from your sources with citations, and nothing changes in any system until you confirm.
        </p>
        <div className="mt-3 flex flex-wrap gap-1.5">
          {counts.map(([label, n]) => (
            <span key={label} className="rounded-full border border-border/70 bg-bg/70 px-2.5 py-0.5 text-[11.5px] text-fg-muted">
              {n} {label.toLowerCase()}
            </span>
          ))}
          <span className="rounded-full border border-border/70 bg-bg/70 px-2.5 py-0.5 text-[11.5px] text-fg-muted">mail, meetings & docs</span>
        </div>
      </div>
      <div>
        <p className="mb-2 text-[11.5px] font-semibold uppercase tracking-wide text-fg-subtle">Try saying</p>
        <div className="grid gap-2 sm:grid-cols-2">
          {info.examples.map((t) => (
            <button
              key={t}
              type="button"
              onClick={() => onAsk(t)}
              className="group flex items-start gap-2 rounded-xl border border-border/60 bg-bg-subtle/60 px-3 py-2.5 text-left text-[13px] text-fg-muted transition-colors hover:border-brand-500/50 hover:bg-brand-500/[0.05] hover:text-fg"
            >
              <UIcon name="solar:chat-round-line-linear" size={15} className="mt-0.5 shrink-0 text-brand-500/70 group-hover:text-brand-500" aria-hidden />
              <span>“{t}”</span>
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}

const KIND_ICON: Record<string, string> = {
  create_work_order: 'solar:clipboard-list-linear',
  open_incident: 'solar:danger-triangle-linear',
  raise_ticket: 'solar:ticket-linear',
  create_issue: 'solar:ticket-linear',
  log_fault: 'solar:bug-linear',
  page_oncall: 'solar:bell-bing-linear',
  update_inventory: 'solar:box-linear',
  set_feature_flag: 'solar:flag-linear',
  update_crm: 'solar:user-id-linear',
  capture_knowledge: 'solar:lightbulb-minimalistic-linear',
  hand_off_to_agent: 'solar:cpu-bolt-linear',
};

const TOOL_ICON: Record<string, string> = {
  search_knowledge: 'solar:magnifer-linear',
  check_stock: 'solar:box-linear',
  check_service: 'solar:server-square-linear',
  find_customer: 'solar:user-id-linear',
  find_expert: 'solar:users-group-rounded-linear',
  shift_report: 'solar:document-text-linear',
  whats_going_on: 'solar:radar-2-linear',
};

function EntryView({ entry, action, onConfirm, onCancel }: { entry: Entry; action?: VoiceAction; onConfirm: (id: string) => void; onCancel: (id: string) => void }) {
  if (entry.kind === 'you') {
    return (
      <div className="flex justify-end">
        <div className="max-w-[85%] rounded-2xl rounded-br-md bg-brand-500 px-3.5 py-2 text-[14px] leading-relaxed text-white shadow-sm">
          {entry.text}
          {entry.lang && <span className="ml-2 rounded bg-white/20 px-1 py-px text-[10px] font-medium">{LANG[entry.lang] ?? entry.lang}</span>}
        </div>
      </div>
    );
  }
  if (entry.kind === 'agent') {
    return (
      <div className="flex items-start gap-2.5">
        <div className="mt-0.5 grid h-7 w-7 shrink-0 place-items-center rounded-full bg-gradient-to-br from-brand-400 to-brand-600 text-white">
          <UIcon name="solar:soundwave-bold" size={14} aria-hidden />
        </div>
        <div className="min-w-0 max-w-[85%]">
          <div className="rounded-2xl rounded-tl-md border border-border/60 bg-bg px-3.5 py-2 text-[14px] leading-relaxed">{entry.text}</div>
          {entry.sources && entry.sources.length > 0 && (
            <div className="mt-1.5 flex flex-wrap gap-1.5" data-testid="answer-sources">
              {entry.sources.map((h, i) => (
                <span key={h.id} title={h.snippet} className="flex max-w-[16rem] items-center gap-1 rounded-full border border-border/70 bg-bg-subtle px-2 py-0.5 text-[11px] text-fg-muted">
                  <span className="font-semibold text-brand-500">{i + 1}</span>
                  <span className="truncate">{h.title}</span>
                  <span className="shrink-0 text-fg-subtle">· {h.date.slice(0, 7)}</span>
                </span>
              ))}
            </div>
          )}
        </div>
      </div>
    );
  }
  if (entry.kind === 'note') {
    return (
      <div className="flex items-center gap-2 text-[11px] text-fg-subtle">
        <span className="h-px flex-1 bg-border/60" />
        {entry.text}
        <span className="h-px flex-1 bg-border/60" />
      </div>
    );
  }
  if (entry.kind === 'tool') {
    if (entry.name === 'propose_action' || entry.name === 'confirm_action' || entry.name === 'cancel_action') return null;
    const q = (entry.args.query ?? entry.args.item ?? entry.args.name ?? entry.args.topic ?? '') as string;
    const n = entry.name === 'search_knowledge' ? ((entry.result?.results as unknown[]) ?? []).length : undefined;
    return (
      <div className="ml-9 flex items-center gap-2 text-[12px] text-fg-muted">
        <span className="flex min-w-0 items-center gap-1.5 rounded-full border border-border/60 bg-bg-subtle/70 px-2.5 py-1">
          {entry.result ? <UIcon name={TOOL_ICON[entry.name] ?? 'solar:check-circle-linear'} size={13} className="shrink-0 text-brand-500" aria-hidden /> : <Spinner size="sm" />}
          <span className="font-medium">{TOOL_LABEL[entry.name] ?? entry.name}</span>
          {q && <span className="truncate text-fg-subtle">“{q}”</span>}
          {n !== undefined && <span className="shrink-0 text-fg-subtle">· {n} sources</span>}
          {entry.ms !== undefined && <span className="shrink-0 tabular-nums text-fg-subtle">· {entry.ms} ms</span>}
        </span>
      </div>
    );
  }
  if (!action) return null;
  let recordId = '';
  try {
    const r = JSON.parse(action.result || '{}');
    recordId = r.id ?? r.sku ?? '';
  } catch {
    recordId = '';
  }
  const step = action.status === 'pending' ? 1 : action.status === 'done' ? 3 : 2;
  const stopped = action.status === 'cancelled' || action.status === 'failed' || action.status === 'rejected';
  const waiting = action.status === 'awaiting_approval';
  return (
    <div
      data-testid="action-card"
      className={cx(
        'ml-9 overflow-hidden rounded-xl border bg-bg shadow-sm',
        action.status === 'pending' ? 'border-brand-500/50 ring-2 ring-brand-500/15' : action.status === 'done' ? 'border-success/40' : 'border-border/70',
      )}
    >
      <div className="flex items-center gap-2 border-b border-border/50 bg-bg-subtle/60 px-3 py-2">
        <UIcon name={KIND_ICON[action.kind] ?? 'solar:clipboard-check-linear'} size={16} className="text-brand-500" aria-hidden />
        <span className="text-[12px] font-semibold uppercase tracking-wide text-fg-muted">{action.kind.replace(/_/g, ' ')}</span>
        <span className="ml-auto font-mono text-[11px] text-fg-subtle">{action.id}</span>
      </div>
      <div className="px-3 py-2.5">
        <p className="text-[14.5px] font-medium">{action.readback}</p>
        <ol className="mt-2.5 flex items-center gap-1.5 text-[11px]" aria-label="Progress">
          {['Proposed', stopped ? (action.status === 'cancelled' ? 'Cancelled' : action.status === 'rejected' ? 'Not approved' : 'Failed') : waiting ? 'Waiting for approval' : 'Confirmed', 'Saved'].map((label, i) => {
            const on = stopped ? i === 0 || i === 1 : waiting ? i === 0 : i < step;
            const bad = stopped && i === 1;
            return (
              <li key={label} className="flex items-center gap-1.5">
                {i > 0 && <span className={cx('h-px w-5', on ? (bad ? 'bg-danger/50' : 'bg-success/60') : 'bg-border')} />}
                <span className={cx('flex items-center gap-1', on ? (bad ? 'text-danger' : 'text-success') : 'text-fg-subtle')}>
                  <UIcon name={on ? (bad ? 'solar:close-circle-bold' : 'solar:check-circle-bold') : 'solar:record-linear'} size={13} aria-hidden />
                  {label}
                </span>
              </li>
            );
          })}
        </ol>
        {action.status === 'done' && recordId && (
          <p className="mt-2 text-[12.5px] text-success">
            Saved as <span className="font-mono font-semibold">{recordId}</span>
            {action.kind === 'hand_off_to_agent' && (
              <>
                {' · '}
                <a className="underline" href="/tasks">
                  open in Tasks
                </a>
              </>
            )}
          </p>
        )}
        {action.status === 'failed' && <p className="mt-2 text-[12.5px] text-danger">{action.result}</p>}
        {waiting && (
          <p className="mt-2 flex items-center gap-1.5 text-[12.5px] text-warning">
            <UIcon name="solar:shield-user-linear" size={14} aria-hidden />
            Sent for approval; it is written once approved.
          </p>
        )}
        {action.status === 'pending' && (
          <div className="mt-3 flex gap-2">
            <Button size="md" onClick={() => onConfirm(action.id)}>
              <UIcon name="solar:check-read-linear" size={16} aria-hidden /> Confirm
            </Button>
            <Button size="md" variant="ghost" onClick={() => onCancel(action.id)}>
              Cancel
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="mb-5">
      <h3 className="mb-2 text-[11.5px] font-semibold uppercase tracking-wide text-fg-subtle">{title}</h3>
      {children}
    </section>
  );
}

function Understood({ you, tools, hits, onMap }: { you: { text: string; lang?: string } | null; tools: { name: string; args: Record<string, unknown>; ms?: number }[]; hits: Hit[]; onMap?: () => void }) {
  if (!you && tools.length === 0) return <p className="text-[13px] text-fg-muted">After you speak, this shows what was heard, the intent, the sources used and how the answer was grounded.</p>;
  return (
    <div>
      {you && (
        <Section title="Heard">
          <p className="text-[14px]">“{you.text.trim()}”</p>
          {you.lang && <p className="mt-1 text-[12px] text-fg-subtle">Language: {LANG[you.lang] ?? you.lang}</p>}
        </Section>
      )}
      {tools.length > 0 && (
        <Section title="Intent and steps">
          <ol className="space-y-1.5">
            {tools.map((t, i) => (
              <li key={i} className="rounded-lg border border-border/60 bg-bg-subtle/60 px-2.5 py-1.5 text-[12.5px]">
                <div className="flex items-center justify-between">
                  <span className="font-medium">{TOOL_LABEL[t.name] ?? t.name}</span>
                  {t.ms !== undefined && <span className="tabular-nums text-fg-subtle">{t.ms} ms</span>}
                </div>
                <pre className="mt-1 whitespace-pre-wrap break-words font-mono text-[11px] text-fg-muted">{JSON.stringify(t.args, null, 0)}</pre>
              </li>
            ))}
          </ol>
        </Section>
      )}
      {hits.length > 0 && onMap && (
        <button type="button" onClick={onMap} className="mb-3 flex w-full items-center justify-center gap-1.5 rounded-lg border border-brand-500/40 bg-brand-500/[0.06] py-1.5 text-[12.5px] font-medium text-brand-600 hover:bg-brand-500/10 dark:text-brand-300">
          <UIcon name="solar:share-circle-linear" size={14} aria-hidden /> See how it connects on the context map
        </button>
      )}
      {hits.length > 0 && (
        <Section title="Grounded in">
          <ul className="space-y-2">
            {hits.map((h, i) => {
              const top = hits[0];
              const superseded = i > 0 && h.date < top.date && h.authority < top.authority;
              return (
                <li key={h.id} className={cx('rounded-xl border p-2.5', i === 0 ? 'border-brand-500/40 bg-brand-500/[0.05]' : 'border-border/60 bg-bg-subtle/60', superseded && 'opacity-70')}>
                  <div className="flex items-start gap-2">
                    <span className="mt-px grid h-4 w-4 shrink-0 place-items-center rounded-full bg-brand-500/15 text-[10px] font-semibold text-brand-500">{i + 1}</span>
                    <span className="min-w-0 flex-1 text-[12.5px] font-medium">{h.title}</span>
                    <Chip size="sm" tone={h.lang === 'en' ? 'neutral' : 'brand'}>
                      {LANG[h.lang] ?? h.lang}
                    </Chip>
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 pl-6 text-[11px] text-fg-subtle">
                    <span>{h.kind}</span>·<span>{h.source}</span>·<span>{h.date}</span>
                    {i === 0 && <span className="rounded bg-success/12 px-1.5 py-px font-medium text-success">Used · {AUTHORITY[h.authority] ?? 'source'}</span>}
                    {superseded && <span className="rounded bg-warning/15 px-1.5 py-px font-medium text-warning">Superseded by #1</span>}
                  </div>
                  <p className="mt-1 line-clamp-3 pl-6 text-[12px] text-fg-muted">{h.snippet}</p>
                </li>
              );
            })}
          </ul>
        </Section>
      )}
    </div>
  );
}

const AUTHORITY: Record<number, string> = {
  3: 'policy grade',
  2: 'reference',
  1: 'team notes',
};

function Systems({ state, pack }: { state?: FieldState; pack: Pack }) {
  if (!state) return <Spinner label="Loading systems" />;
  const L = SYSTEM_LABELS[pack];
  const recent = (r: { createdAt: string }) => Date.now() - Date.parse(r.createdAt) < 10 * 60_000;
  const recList = (rows: Rec[] | null, empty: string) =>
    rows && rows.length ? (
      <ul className="space-y-1">
        {rows.slice(0, 6).map((r) => (
          <li key={r.id} className={cx('rounded-md px-2 py-1 text-[12.5px]', recent(r) ? 'bg-success/10' : '')}>
            <span className="font-mono text-[11.5px] text-fg-subtle">{r.id}</span> {r.assetId ? `${r.assetId} · ` : ''}
            {r.code ? `${r.code} · ` : ''}
            {r.title} <span className="text-fg-subtle">· {r.priority} · {r.status}</span>
          </li>
        ))}
      </ul>
    ) : (
      <p className="text-[12px] text-fg-subtle">{empty}</p>
    );
  const assets = state.assets ?? [];
  const customers = state.customers ?? [];
  const software = pack === 'software';
  return (
    <div>
      {assets.length > 0 && (
        <Section title={L.assets}>
          <ul className="space-y-1.5">
            {assets.map((a) => (
              <li key={a.id} className="text-[12.5px]">
                <div className="flex justify-between gap-2">
                  <span className="min-w-0 truncate">
                    <span className="font-medium">{a.name}</span> <span className="text-fg-subtle">· {a.location}</span>
                  </span>
                  <span className={cx('shrink-0', a.status === 'degraded' || a.status === 'down' ? 'text-warning' : 'text-fg-subtle')}>{a.status}</span>
                </div>
              </li>
            ))}
          </ul>
        </Section>
      )}
      <Section title={L.stock}>
        <ul className="space-y-1">
          {(state.inventory ?? []).map((i) => (
            <li key={i.sku} className="flex justify-between gap-2 text-[12.5px]">
              <span className="min-w-0 truncate">
                {software ? <span className="font-mono text-[12px]">{i.sku}</span> : i.name} <span className="text-fg-subtle">· {software ? i.location : i.location}</span>
              </span>
              <span className={cx('shrink-0 tabular-nums', !software && i.qty <= i.reorderAt ? 'text-warning' : '')}>
                {software ? `${i.qty}%` : `${i.qty} ${i.unit}`}
              </span>
            </li>
          ))}
        </ul>
      </Section>
      {(software || (state.workOrders ?? []).length > 0 || pack === 'factory') && <Section title={L.workOrders}>{recList(state.workOrders, 'None yet.')}</Section>}
      <Section title={L.tickets}>{recList(state.tickets, 'None yet.')}</Section>
      <Section title={L.faults}>{recList(state.faults, 'None yet.')}</Section>
      {customers.length > 0 && (
        <Section title={L.customers}>
          <ul className="space-y-1.5">
            {customers.map((c) => (
              <li key={c.id} className="text-[12.5px]">
                <span className="font-medium">{c.name}</span> <span className="text-fg-subtle">· {c.id} · {c.city}</span>
                <p className="text-[11.5px] text-fg-subtle">
                  {c.product} · {software ? 'renewal' : 'warranty'} {c.warrantyUntil} · last {software ? 'touch' : 'visit'} {c.lastVisit}
                </p>
                {c.notes && <p className="whitespace-pre-line text-[11.5px] text-fg-muted">{c.notes}</p>}
              </li>
            ))}
          </ul>
        </Section>
      )}
    </div>
  );
}

function Tile({ label, value, hint }: { label: string; value: ReactNode; hint?: string }) {
  return (
    <div className="rounded-xl border border-border/60 bg-bg-subtle/60 p-3">
      <p className="text-[11.5px] text-fg-subtle">{label}</p>
      <p className="mt-0.5 text-[20px] font-semibold tabular-nums">{value}</p>
      {hint && <p className="text-[11px] text-fg-subtle">{hint}</p>}
    </div>
  );
}

// Gemini 3.8 Live list prices per 1M tokens: audio in $3.00, audio out $12.00 (aistudio.google.com/docs/models/gemini-3.8-live, Nov 2026).
const USD_PER_IN = 3 / 1e6;
const USD_PER_OUT = 12 / 1e6;

function Sparkline({ values }: { values: number[] }) {
  if (values.length < 2) return <p className="text-[11.5px] text-fg-subtle">The latency trend appears after two answers.</p>;
  const w = 320;
  const h = 64;
  const max = Math.max(1500, ...values);
  const x = (i: number) => (i / (values.length - 1)) * w;
  const y = (v: number) => h - (v / max) * (h - 6) - 3;
  const target = y(1000);
  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="h-16 w-full" role="img" aria-label="First-audio latency per answer this session">
      <line x1={0} x2={w} y1={target} y2={target} stroke="currentColor" strokeDasharray="4 4" className="text-fg-subtle/50" />
      <polyline fill="none" stroke="currentColor" strokeWidth={2} strokeLinejoin="round" className="text-brand-500" points={values.map((v, i) => `${x(i)},${y(v)}`).join(' ')} />
      {values.map((v, i) => (
        <circle key={i} cx={x(i)} cy={y(v)} r={2.5} className={v < 1000 ? 'fill-success' : 'fill-warning'} />
      ))}
    </svg>
  );
}

interface EvalSummary {
  pack: string;
  total: number;
  top1: number;
  top3: number;
  crossLang: number;
  crossTop1: number;
  results:
    | {
        query: string;
        original: string;
        lang: string;
        expect: string;
        rank: number;
        top: string;
      }[]
    | null;
}

// Assumed manual baseline per resolved request: ~4 min to find the answer across tools, ~3 min to key the record in.
const MIN_SEARCH = 4;
const MIN_ENTRY = 3;

function MetricsView({ m, history, ev }: { m?: Metrics; history: number[]; ev?: EvalSummary }) {
  const cost = useMemo(() => (m && m.turns ? (m.inTokens * USD_PER_IN + m.outTokens * USD_PER_OUT) / m.turns : 0), [m]);
  if (!m) return <Spinner label="Loading metrics" />;
  return (
    <div className="space-y-3">
      <div className="rounded-xl border border-border/60 bg-bg-subtle/60 p-3">
        <div className="mb-1 flex items-baseline justify-between">
          <p className="text-[11.5px] text-fg-subtle">First audio, this session</p>
          <p className="text-[11px] text-fg-subtle">dashed line = 1 s target</p>
        </div>
        <Sparkline values={history} />
      </div>
      <div className="grid grid-cols-2 gap-2.5">
        <Tile label="Turns" value={m.turns} />
        <Tile label="First audio p50" value={m.p50FirstAudioMs ? `${m.p50FirstAudioMs} ms` : '–'} hint={m.p90FirstAudioMs ? `p90 ${m.p90FirstAudioMs} ms` : undefined} />
        <Tile label="Avg tool time" value={m.avgToolMs ? `${m.avgToolMs} ms` : '–'} />
        <Tile label="Actions completed" value={`${m.actionsDone}/${m.actionsTotal}`} />
        <Tile label="Languages heard" value={(m.languages ?? []).length || '–'} hint={(m.languages ?? []).map((l) => LANG[l] ?? l).join(', ') || undefined} />
        <Tile label="Cost per turn" value={cost ? `$${cost.toFixed(4)}` : '–'} hint={cost ? `≈ ₹${(cost * 88).toFixed(2)} (upper bound)` : undefined} />
        <Tile
          label="Time saved (est.)"
          value={m.turns ? `${m.turns * MIN_SEARCH + m.actionsDone * MIN_ENTRY} min` : '–'}
          hint={`${MIN_SEARCH} min per answer, ${MIN_ENTRY} min per record`}
        />
        <Tile
          label="Answer accuracy"
          value={ev && ev.total ? `${Math.round((ev.top1 / ev.total) * 100)}%` : '–'}
          hint={ev && ev.total ? `${ev.top1}/${ev.total} golden questions · cross-language ${ev.crossTop1}/${ev.crossLang}` : undefined}
        />
      </div>
      {ev && (ev.results ?? []).length > 0 && (
        <details className="rounded-xl border border-border/60 bg-bg-subtle/60 p-3 text-[12px]">
          <summary className="cursor-pointer text-[11.5px] text-fg-subtle">Golden questions (right source must come first)</summary>
          <ul className="mt-2 space-y-1">
            {(ev.results ?? []).map((r) => (
              <li key={r.original} className="flex items-start gap-1.5">
                <UIcon name={r.rank === 1 ? 'solar:check-circle-bold' : 'solar:close-circle-bold'} size={13} className={cx('mt-0.5 shrink-0', r.rank === 1 ? 'text-success' : 'text-danger')} aria-hidden />
                <span className="min-w-0">
                  “{r.original}” <span className="text-fg-subtle">→ {r.expect}</span>
                </span>
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  );
}

function SettingsModal({ open, onClose, hint, fromEnv, voice, pack, approvals, maskPersonal, onSaved }: { open: boolean; onClose: () => void; hint?: string; fromEnv?: boolean; voice?: string; pack: Pack | ''; approvals?: boolean; maskPersonal?: boolean; onSaved: () => void }) {
  const [needApproval, setNeedApproval] = useState(approvals ?? true);
  const [mask, setMask] = useState(maskPersonal ?? true);
  useEffect(() => setNeedApproval(approvals ?? true), [approvals]);
  useEffect(() => setMask(maskPersonal ?? true), [maskPersonal]);
  const [key, setKey] = useState('');
  const [v, setV] = useState(voice ?? '');
  const [org, setOrg] = useState<Pack | ''>(pack);
  useEffect(() => setOrg(pack), [pack]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  useEffect(() => setV(voice ?? ''), [voice]);
  const save = async () => {
    setBusy(true);
    setErr('');
    try {
      await call('/api/v1/voice/config', {
        method: 'PUT',
        body: JSON.stringify({
          ...(key ? { apiKey: key } : {}),
          voice: v,
          approvals: needApproval,
          maskPersonal: mask,
          ...(org && org !== pack ? { pack: org } : {}),
        }),
      });
      setKey('');
      onSaved();
      onClose();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="Voice settings"
      size="sm"
      footer={
        <>
          <Button size="sm" variant="ghost" onClick={onClose}>
            Close
          </Button>
          <Button size="sm" onClick={() => void save()} loading={busy}>
            Save
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        {hint?.startsWith('Vertex AI') ? (
          <div className="space-y-1">
            <span className="text-[12.5px] font-medium">Gemini</span>
            <div className="flex items-center gap-2 rounded-lg border border-border bg-bg-subtle px-3 py-2.5">
              <span className="h-2 w-2 shrink-0 rounded-full bg-success" aria-hidden />
              <span className="text-[13px]">Connected through Google Cloud Vertex AI</span>
            </div>
            <span className="block text-[11.5px] text-fg-subtle">
              {hint.replace(/^Vertex AI · /, '')} · uses this server’s Google Cloud identity, no API key needed.
            </span>
          </div>
        ) : (
          <label className="block space-y-1">
            <span className="text-[12.5px] font-medium">Gemini API key</span>
            <Input type="password" value={key} onChange={(e) => setKey(e.target.value)} placeholder={hint ? `Saved: ${hint}` : 'Paste a key from Google AI Studio'} aria-label="Gemini API key" disabled={fromEnv} />
            <span className="block text-[11.5px] text-fg-subtle">{fromEnv ? 'Set by GEMINI_API_KEY on the server.' : 'Stored only in this server’s local database.'}</span>
          </label>
        )}
        <label className="block space-y-1">
          <span className="text-[12.5px] font-medium">Organisation type</span>
          <select
            value={org}
            onChange={(e) => setOrg(e.target.value as Pack)}
            aria-label="Organisation type"
            className="w-full rounded-lg border border-border bg-bg-subtle px-2.5 py-1.5 text-[13px]"
          >
            {!org && <option value="">Choose…</option>}
            {(Object.keys(PACK_INFO) as Pack[]).map((id) => (
              <option key={id} value={id}>
                {PACK_INFO[id].name}
              </option>
            ))}
          </select>
          {org && org !== pack && <span className="block text-[11.5px] text-warning">Switching reloads that organisation’s demo data. Tips captured by voice are kept.</span>}
        </label>
        <label className="block space-y-1">
          <span className="text-[12.5px] font-medium">Voice (optional)</span>
          <Input value={v} onChange={(e) => setV(e.target.value)} placeholder="e.g. Kore" aria-label="Voice name" />
        </label>
        <label className="flex items-start gap-2">
          <input type="checkbox" checked={needApproval} onChange={(e) => setNeedApproval(e.target.checked)} className="mt-0.5" />
          <span className="text-[12.5px]">
            <span className="font-medium">Approval for risky actions</span>
            <span className="block text-[11.5px] text-fg-subtle">High priority, SEV1/SEV2, feature flags and large stock changes wait for a senior person.</span>
          </span>
        </label>
        <label className="flex items-start gap-2">
          <input type="checkbox" checked={mask} onChange={(e) => setMask(e.target.checked)} className="mt-0.5" />
          <span className="text-[12.5px]">
            <span className="font-medium">Hide personal details in logs</span>
            <span className="block text-[11.5px] text-fg-subtle">Phone numbers, emails, Aadhaar, PAN and card numbers are masked before anything is saved.</span>
          </span>
        </label>
        {err && <p className="text-[12.5px] text-danger">{err}</p>}
      </div>
    </Modal>
  );
}

function ReportView({ tick }: { tick: number }) {
  const day = new Date().toISOString().slice(0, 10);
  const report = useQuery({
    queryKey: ['voice-report', day, tick],
    queryFn: () => call<{ markdown: string }>(`/api/v1/voice/report?day=${day}`),
  });
  const tips = useQuery({
    queryKey: ['voice-captured', tick],
    queryFn: () =>
      call<{
        tips:
          | {
              id: string;
              title: string;
              lang: string;
              body: string;
              updatedAt: string;
            }[]
          | null;
      }>('/api/v1/voice/captured'),
  });
  const [copied, setCopied] = useState(false);
  const download = async () => {
    const token = tokenStore.get();
    const res = await fetch(`${apiBase()}/api/v1/voice/report?day=${day}&format=html`, { headers: token ? { Authorization: `Bearer ${token}` } : {} });
    const url = URL.createObjectURL(await res.blob());
    const a = document.createElement('a');
    a.href = url;
    a.download = `shift-report-${day}.html`;
    a.click();
    URL.revokeObjectURL(url);
  };
  return (
    <div data-testid="shift-report">
      <div className="mb-3 flex flex-wrap gap-2">
        <Button size="sm" variant="secondary" onClick={() => void report.refetch()}>
          <UIcon name="solar:refresh-linear" size={14} aria-hidden /> Refresh
        </Button>
        <Button
          size="sm"
          variant="secondary"
          disabled={!report.data}
          onClick={() => {
            void navigator.clipboard?.writeText(report.data?.markdown ?? '');
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
          }}
        >
          <UIcon name="solar:copy-linear" size={14} aria-hidden /> {copied ? 'Copied' : 'Copy'}
        </Button>
        <Button size="sm" variant="secondary" onClick={() => void download()}>
          <UIcon name="solar:download-linear" size={14} aria-hidden /> Download
        </Button>
      </div>
      {report.isLoading ? <Spinner label="Building report" /> : report.data ? <MarkdownView source={report.data.markdown} className="text-[13px]" /> : <p className="text-[12.5px] text-danger">Could not build the report.</p>}
      {(tips.data?.tips ?? []).length > 0 && (
        <Section title="Team knowledge captured by voice">
          <ul className="space-y-1.5">
            {(tips.data?.tips ?? []).map((t) => (
              <li key={t.id} className="rounded-lg border border-border/60 bg-bg-subtle/60 p-2.5 text-[12.5px]">
                <span className="font-medium">{t.title}</span> <span className="text-fg-subtle">· {LANG[t.lang] ?? t.lang} · {t.updatedAt.slice(0, 10)}</span>
                <p className="mt-0.5 text-fg-muted">{t.body}</p>
              </li>
            ))}
          </ul>
        </Section>
      )}
    </div>
  );
}

function Pill({ tone, children }: { tone: 'warn' | 'bad' | 'ok' | 'muted'; children: ReactNode }) {
  const cls = {
    warn: 'bg-warning/15 text-warning',
    bad: 'bg-danger/12 text-danger',
    ok: 'bg-success/12 text-success',
    muted: 'bg-bg-muted text-fg-muted',
  }[tone];
  return <span className={cx('shrink-0 rounded px-1.5 py-px text-[10.5px] font-semibold uppercase tracking-wide', cls)}>{children}</span>;
}

function BriefingView({ data, pack, onDecide }: { data?: { briefing: Briefing; profile?: Profile; messages?: { id: string; from: string; text: string; at: string; channel: string }[] | null; approvals?: VoiceAction[] | null }; pack: Pack; onDecide?: (id: string, approve: boolean) => void }) {
  if (!data) return <Spinner label="Building briefing" />;
  const b = data.briefing;
  const pr = data.profile;
  const L = SYSTEM_LABELS[pack];
  const nothing = !(b.degraded?.length || b.lowStock?.length || b.open?.length || b.pending?.length);
  return (
    <div data-testid="briefing">
      {pr && (
        <Section title="Who’s speaking">
          <div className="rounded-xl border border-border/60 bg-bg-subtle/60 p-3">
            <p className="text-[13.5px] font-semibold">{pr.person.name}</p>
            <p className="text-[12px] text-fg-muted">{pr.person.role}</p>
            <p className="mt-1.5 text-[12px] text-fg-muted">
              Focus: <span className="text-fg">{pr.person.focus}</span>
            </p>
            <div className="mt-2 flex flex-wrap gap-1.5 text-[11px]">
              <span className="rounded-full bg-bg px-2 py-0.5 text-fg-muted">Prefers {LANG[pr.person.lang] ?? pr.person.lang}</span>
              <span className="rounded-full bg-bg px-2 py-0.5 text-fg-muted">{pr.turns} past questions</span>
              {(pr.languages ?? []).map((l) => (
                <span key={l.key} className="rounded-full bg-brand-500/10 px-2 py-0.5 text-brand-600 dark:text-brand-300">
                  {LANG[l.key] ?? l.key} ×{l.count}
                </span>
              ))}
            </div>
            {(pr.topics ?? []).length > 0 && (
              <p className="mt-2 text-[12px] text-fg-muted">
                Usually asks about: <span className="text-fg">{(pr.topics ?? []).map((t) => `${t.key} (${t.count})`).join(', ')}</span>
              </p>
            )}
            {(pr.recent ?? []).length > 0 && <p className="mt-1 truncate text-[11.5px] text-fg-subtle">Last: “{pr.recent![0].text}”</p>}
          </div>
        </Section>
      )}

      {(data.approvals ?? []).length > 0 && (
        <Section title="Waiting for your approval">
          <ul className="space-y-2">
            {(data.approvals ?? []).map((a) => (
              <li key={a.id} className="rounded-xl border border-warning/40 bg-warning/5 p-2.5" data-testid="approval">
                <p className="text-[13px] font-medium">{a.readback}</p>
                <p className="mt-0.5 text-[11.5px] text-fg-subtle">
                  {a.id} · asked by {a.requestedBy || 'a team member'}
                </p>
                {onDecide && (
                  <div className="mt-2 flex gap-2">
                    <Button size="sm" onClick={() => onDecide(a.id, true)}>
                      Approve
                    </Button>
                    <Button size="sm" variant="ghost" onClick={() => onDecide(a.id, false)}>
                      Reject
                    </Button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        </Section>
      )}

      {(data.messages ?? []).length > 0 && (
        <Section title="Messages for you">
          <ul className="space-y-1.5">
            {(data.messages ?? []).map((m) => (
              <li key={m.id} className="rounded-lg border border-border/60 bg-bg-subtle/60 px-2.5 py-1.5 text-[12.5px]">
                <span className="font-medium">{m.from}</span>
                {m.channel === 'team' && <span className="text-fg-subtle"> to the team</span>}
                <span className="text-fg-subtle"> · {new Date(m.at).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })}</span>
                <p className="mt-0.5 text-fg">{m.text}</p>
              </li>
            ))}
          </ul>
        </Section>
      )}

      <Section title="What’s going on">
        {nothing && <p className="text-[12.5px] text-fg-muted">All clear: nothing degraded, low or waiting.</p>}
        <ul className="space-y-1.5">
          {(b.degraded ?? []).map((a) => (
            <li key={a.id} className="flex items-start gap-2 text-[12.5px]">
              <Pill tone="bad">{a.status}</Pill>
              <span className="min-w-0">
                <span className="font-medium">{a.name}</span> <span className="text-fg-subtle">· {a.notes}</span>
              </span>
            </li>
          ))}
          {(b.lowStock ?? []).map((i) => (
            <li key={i.sku} className="flex items-start gap-2 text-[12.5px]">
              <Pill tone="warn">low</Pill>
              <span className="min-w-0">
                {i.name} <span className="text-fg-subtle">· {i.qty} {i.unit} at {i.location}</span>
              </span>
            </li>
          ))}
          {(b.open ?? []).map((r) => (
            <li key={r.id} className="flex items-start gap-2 text-[12.5px]">
              <Pill tone={r.priority === 'high' || r.priority === 'critical' || r.priority === 'SEV1' ? 'warn' : 'muted'}>open</Pill>
              <span className="min-w-0">
                <span className="font-mono text-[11.5px] text-fg-subtle">{r.id}</span> {r.title}
              </span>
            </li>
          ))}
          {(b.pending ?? []).map((a) => (
            <li key={a.id} className="flex items-start gap-2 text-[12.5px]">
              <Pill tone="muted">confirm?</Pill>
              <span className="min-w-0">{a.readback}</span>
            </li>
          ))}
        </ul>
      </Section>

      <Section title="Recurring problems">
        {(b.recurring ?? []).length === 0 ? (
          <p className="text-[12.5px] text-fg-muted">No repeat pattern in the last 180 days of {L.tickets.toLowerCase()} and {L.workOrders.toLowerCase()}.</p>
        ) : (
          <ul className="space-y-2">
            {(b.recurring ?? []).map((r) => (
              <li key={r.key} className="rounded-xl border border-warning/30 bg-warning/[0.06] p-2.5">
                <div className="flex items-center gap-2">
                  <UIcon name="solar:repeat-linear" size={15} className="text-warning" aria-hidden />
                  <span className="text-[13px] font-semibold">{r.key}</span>
                  <span className="ml-auto text-[11.5px] tabular-nums text-fg-muted">×{r.count}</span>
                  {r.open && <Pill tone="bad">active</Pill>}
                </div>
                <p className="mt-1 text-[12px] text-fg-muted">{r.note}.</p>
                <p className="mt-0.5 font-mono text-[11px] text-fg-subtle">{r.ids.join(' · ')}</p>
              </li>
            ))}
          </ul>
        )}
      </Section>

      <Section title="Learned automatically">
        {(b.learned ?? []).length === 0 ? (
          <p className="text-[12.5px] text-fg-muted">Confirmed actions and saved tips become searchable knowledge here.</p>
        ) : (
          <ul className="space-y-1.5">
            {(b.learned ?? []).map((d) => (
              <li key={d.id} className="rounded-lg border border-border/60 bg-bg-subtle/60 p-2 text-[12px]">
                <div className="flex items-center gap-1.5">
                  <UIcon name={d.kind === 'captured' ? 'solar:lightbulb-minimalistic-linear' : 'solar:book-bookmark-linear'} size={13} className="shrink-0 text-brand-500" aria-hidden />
                  <span className="min-w-0 truncate font-medium">{d.title.replace(/^Learned: /, '')}</span>
                  <span className="ml-auto shrink-0 text-[10.5px] text-fg-subtle">{d.updatedAt.slice(0, 10)}</span>
                </div>
                <p className="mt-0.5 line-clamp-2 text-fg-muted">{d.body}</p>
              </li>
            ))}
          </ul>
        )}
      </Section>
    </div>
  );
}
