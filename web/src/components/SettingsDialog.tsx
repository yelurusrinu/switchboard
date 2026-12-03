import { digestOff, setDigestOff } from '../lib/digest';
import { setInboxSimple, useInboxSimple } from '../lib/inboxSimple';
import { showInboxGuide } from './InboxGuide';
import { setMailView, useMailView } from '../lib/mailView';
import { Modal, UIcon } from '@equal-work/ui';
import { useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { ThemeChoice } from '../lib/theme';
import { PetPicker } from './PetPicker';
import { UpdateSetting } from './NativeUpdater';
import { setTriageEnabled, triageEnabled } from '../lib/triage';
import { api, type User } from '../lib/api';
import { JcodeSetup } from './JcodeSetup';
import { UsersTab } from './UsersTab';
import { TeamsTab } from './TeamsTab';
import { YourAccount } from './YourAccount';
import { FolderBrowser } from './StartProject';

/**
 * Account and preferences.
 *
 * One dialog with two tabs rather than two dialogs: they are the same kind of
 * thing, and someone who opens one often wants the other.
 *
 * The account tab reports rather than edits. Protocol v1 has no user-management
 * surface beyond creating tokens, so an editable name field would be a form
 * that silently does nothing. What it can honestly show is who you are, what
 * that lets you do, and the token that identifies this browser.
 */

export type SettingsTab = 'account' | 'preferences' | 'jcode' | 'users' | 'teams';

interface Props {
  tab: SettingsTab;
  onTabChange: (tab: SettingsTab) => void;
  onClose: () => void;
  user?: User;
  theme: ThemeChoice;
  onThemeChange: (choice: ThemeChoice) => void;
  notificationsOn: boolean;
  onNotificationsChange: () => void;
  /** Whether anyone may create an account. Only shown to an administrator. */
  isAdmin?: boolean;
  /**
   * The instance owner, who alone may install runtimes and hold provider keys.
   *
   * Separate from `isAdmin` because the two grant different things: an admin
   * manages people and teams, a super admin also manages the machine. Showing
   * the AI Providers tab to an admin would be a tab whose every action returns
   * 403.
   */
  isSuperAdmin?: boolean;
}

const BASE_TABS: { id: SettingsTab; label: string; icon: string }[] = [
  { id: 'account', label: 'Account', icon: 'solar:user-circle-bold-duotone' },
  { id: 'preferences', label: 'Preferences', icon: 'solar:settings-bold-duotone' },
];

// jcode's install and provider sign-in are machine-level, not per-account, so
// only an administrator gets to change them — the same gate `signupOpen`
// already uses in PreferencesTab. Read-only visibility for everyone else
// would just be another way of saying "ask an administrator", which the
// onboarding banner in the main shell already says.
// Labelled for what the tab is *for* rather than which binary it configures.
// It sets up the agent runtime and signs in the model providers, and the
// providers are the part anyone comes looking for; "jcode" named an
// implementation detail that someone who had not read the README could not
// map onto anything. The id stays `jcode` so stored tab state and any link
// that names it keep working.
const JCODE_TAB = { id: 'jcode' as const, label: 'AI Providers', icon: 'solar:cpu-bolt-bold-duotone' };

/**
 * Managing people, behind the same administrator gate.
 *
 * Not "Users": the word is about rows in a table, and what this page is about
 * is who can reach this machine. An operator seeing a read-only list of their
 * colleagues learns nothing they can act on.
 */
const USERS_TAB = {
  id: 'users' as const,
  label: 'People',
  icon: 'solar:users-group-rounded-bold-duotone',
};

/**
 * Teams, beside People rather than inside it.
 *
 * They answer different questions: People is who may reach this Manager at
 * all, Teams is who works together and with what rights where. Folding the
 * second into the first would put a per-team role picker on a screen whose
 * subject is the account.
 */
const TEAMS_TAB = {
  id: 'teams' as const,
  label: 'Teams',
  icon: 'solar:users-group-two-rounded-bold-duotone',
};

const THEMES: { value: ThemeChoice; label: string; hint: string; icon: string }[] = [
  { value: 'light', label: 'Light', hint: 'Always the light palette', icon: 'solar:sun-bold-duotone' },
  { value: 'dark', label: 'Dark', hint: 'Always the dark palette', icon: 'solar:moon-bold-duotone' },
  {
    value: 'system',
    label: 'System',
    hint: 'Follow this computer, including when it changes',
    icon: 'solar:monitor-bold-duotone',
  },
];

export function SettingsDialog({
  tab,
  onTabChange,
  onClose,
  user,
  theme,
  onThemeChange,
  notificationsOn,
  onNotificationsChange,
  isAdmin,
  isSuperAdmin,
}: Props) {
  return (
    /*
     * Wider than the default, because this dialog is two columns.
     *
     * `md` is 448px, and the tab rail takes a fixed share of it, so the panel
     * beside it was left with roughly 300px: the jcode tab wrapped "jcode
     * v0.81.6 is installed and connected" over three lines, and every API-key
     * row stacked its label, chip and field. `xl` is 672px, which leaves the
     * panel about as wide as the transcript reads at, and the radio cards stop
     * wrapping mid-phrase.
     */
    <Modal open onClose={onClose} title="Settings" size="xl">
      <div className="flex max-h-[70vh] gap-6">
        <SettingsTabList
          tab={tab}
          onTabChange={onTabChange}
          isAdmin={isAdmin}
          isSuperAdmin={isSuperAdmin}
        />

        <div
          role="tabpanel"
          id={`settings-panel-${tab}`}
          aria-labelledby={`settings-tab-${tab}`}
          tabIndex={0}
          /*
           * The panel scrolls, not the dialog.
           *
           * Modal is `overflow-hidden` with no height limit, so a tall tab was
           * simply cut off: the AI Providers tab is a two-step checklist plus a
           * row per provider, which on a short window ran past the bottom of
           * the app with no way to reach the end of it.
           *
           * Capping the row at 70vh and scrolling here keeps the tab rail
           * still, so the thing you use to leave a long tab does not scroll
           * away with its contents. `min-h-0` is what actually lets this
           * shrink: a flex child's default `min-height: auto` refuses to go
           * below its content, and without it the cap has no effect at all.
           */
          className="min-h-0 min-w-0 flex-1 overflow-y-auto pr-1 focus:outline-none"
        >
          {tab === 'account' ? (
            <AccountTab user={user} />
          ) : tab === 'jcode' ? (
            <JcodeSetup />
          ) : tab === 'teams' ? (
            <TeamsTab />
          ) : tab === 'users' ? (
            <UsersTab currentUserId={user?.id} />
          ) : (
            <PreferencesTab
              theme={theme}
              onThemeChange={onThemeChange}
              notificationsOn={notificationsOn}
              onNotificationsChange={onNotificationsChange}
            />
          )}
        </div>
      </div>
    </Modal>
  );
}

/**
 * These were `<button>`s in a `<nav>`. They look like tabs and behave like tabs
 * — pick one, the panel beside them changes — but a screen reader was told they
 * were navigation links, which promises a change of place rather than a change
 * of panel.
 *
 * A real tablist also brings the keyboard behaviour people expect: arrow keys
 * move between tabs, Home and End jump to the ends, and only the selected tab
 * is a tab stop, so Tab leaves the strip instead of walking through every tab.
 */
function SettingsTabList({
  tab,
  onTabChange,
  isAdmin,
  isSuperAdmin,
}: {
  tab: SettingsTab;
  onTabChange: (tab: SettingsTab) => void;
  isAdmin?: boolean;
  isSuperAdmin?: boolean;
}) {
  const strip = useRef<HTMLDivElement>(null);
  /**
   * Which tabs this account can actually use.
   *
   * AI Providers installs runtimes and writes API keys, which is the super
   * administrator's alone: those routes run `npm install -g` as the service
   * user and can spend the company's model quota. People and Teams are
   * ordinary administration and stay with admin.
   *
   * Hidden rather than disabled, for the reason the People tab already gives:
   * a disabled control with no explanation reads as a bug, where an absent one
   * reads as "not yours".
   */
  const tabs = [
    ...BASE_TABS,
    ...(isSuperAdmin ? [JCODE_TAB] : []),
    ...(isAdmin || isSuperAdmin ? [USERS_TAB, TEAMS_TAB] : []),
  ];

  const move = (event: React.KeyboardEvent) => {
    const index = tabs.findIndex((entry) => entry.id === tab);
    let next = index;
    if (event.key === 'ArrowDown' || event.key === 'ArrowRight') next = index + 1;
    else if (event.key === 'ArrowUp' || event.key === 'ArrowLeft') next = index - 1;
    else if (event.key === 'Home') next = 0;
    else if (event.key === 'End') next = tabs.length - 1;
    else return;

    event.preventDefault();
    // Wrap, so holding an arrow key never dead-ends at either end.
    const target = tabs[(next + tabs.length) % tabs.length];
    onTabChange(target.id);
    // Selection follows focus here, which suits panels this cheap to render.
    strip.current?.querySelector<HTMLElement>(`#settings-tab-${target.id}`)?.focus();
  };

  return (
    <div
      ref={strip}
      role="tablist"
      aria-label="Settings sections"
      aria-orientation="vertical"
      onKeyDown={move}
      className="w-36 shrink-0 space-y-0.5"
    >
      {tabs.map((entry) => {
        const selected = tab === entry.id;
        return (
          <button
            key={entry.id}
            id={`settings-tab-${entry.id}`}
            type="button"
            role="tab"
            aria-selected={selected}
            aria-controls={`settings-panel-${entry.id}`}
            tabIndex={selected ? 0 : -1}
            onClick={() => onTabChange(entry.id)}
            className={[
              'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] transition-colors',
              selected
                ? 'bg-brand-500/10 text-brand-300'
                : 'text-fg-muted hover:bg-bg-muted hover:text-fg',
            ].join(' ')}
          >
            <UIcon name={entry.icon} size={16} aria-hidden />
            {entry.label}
          </button>
        );
      })}
    </div>
  );
}

export function AccountTab({ user }: { user?: User }) {
  const [copied, setCopied] = useState(false);
  if (!user) {
    return <p className="text-[13px] text-fg-muted">Loading your account…</p>;
  }

  return (
    <div className="space-y-3">
      <YourAccount />
      <Field label="Name" value={user.name} />
      <Field label="Role" value={user.role} capitalize />
      <Field label="Signed up" value={new Date(user.createdAt).toLocaleString()} />
      {user.lastSeenAt && (
        <Field label="Last seen" value={new Date(user.lastSeenAt).toLocaleString()} />
      )}

      <div>
        <p className="text-[12px] text-fg-muted">Access token</p>
        <button
          type="button"
          // The token is what identifies this browser, and it is the thing
          // someone needs when setting up a second one or running the checks.
          onClick={() => {
            const token = window.localStorage.getItem('jcode-manager.token') ?? '';
            void navigator.clipboard?.writeText(token);
            setCopied(true);
            window.setTimeout(() => setCopied(false), 1500);
          }}
          className="btn-elevated mt-0.5 rounded border border-border bg-bg-subtle/60 px-2 py-1 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg"
        >
          {copied ? 'Copied' : 'Copy token for this browser'}
        </button>
      </div>

      {/* Said plainly rather than implied by the absence of an edit button. */}
      <p className="border-t border-border/60 pt-3 text-[12px] text-fg-subtle">
        jcode does not expose account editing, so these are shown rather than changed. Signing out
        clears the token stored in this browser; it does not affect your jcode sessions.
      </p>
    </div>
  );
}

/** Light, dark or follow the system. */
export function ThemeSetting({ theme, onThemeChange }: { theme: ThemeChoice; onThemeChange: (choice: ThemeChoice) => void }) {
  return (
  <fieldset>
    <legend className="text-[13px] font-medium text-fg">Theme</legend>
    <div role="radiogroup" aria-label="Theme" className="mt-1.5 space-y-1">
      {THEMES.map((option) => {
        const active = theme === option.value;
        return (
          <button
            key={option.value}
            type="button"
            role="radio"
            aria-checked={active}
            onClick={() => onThemeChange(option.value)}
            className={[
              'flex w-full items-start gap-2 rounded-md border px-2 py-1.5 text-left transition-colors',
              active
                ? 'border-brand-500/50 bg-brand-500/10'
                : 'border-border hover:bg-bg-muted',
            ].join(' ')}
          >
            <UIcon
              name={option.icon}
              size={16}
              className={active ? 'mt-0.5 text-brand-300' : 'mt-0.5 text-fg-muted'}
              aria-hidden
            />
            <span className="min-w-0">
              <span className={`block text-[13px] ${active ? 'text-brand-300' : 'text-fg'}`}>
                {option.label}
              </span>
              {/* System is worth explaining: it is not the same as picking
                  dark, and the difference only shows up hours later. */}
              <span className="block text-[12px] text-fg-muted">{option.hint}</span>
            </span>
          </button>
        );
      })}
    </div>
  </fieldset>
  );
}

/** Be told when an agent finishes or needs you (desktop notifications on or off). */
export function NotificationsSwitch({ notificationsOn, onNotificationsChange }: { notificationsOn: boolean; onNotificationsChange: () => void }) {
  return (
  <fieldset className="border-t border-border/60 pt-3">
    <legend className="text-[13px] font-medium text-fg">Notifications</legend>
    <button
      type="button"
      role="switch"
      aria-checked={notificationsOn}
      onClick={onNotificationsChange}
      className="mt-1.5 flex w-full items-start gap-2 rounded-md border border-border px-2 py-1.5 text-left transition-colors hover:bg-bg-muted"
    >
      <UIcon
        name={notificationsOn ? 'solar:bell-bing-bold-duotone' : 'solar:bell-off-bold-duotone'}
        size={16}
        className={notificationsOn ? 'mt-0.5 text-brand-300' : 'mt-0.5 text-fg-muted'}
        aria-hidden
      />
      <span className="min-w-0">
        <span className="block text-[13px] text-fg">
          {notificationsOn ? 'On' : 'Off'}
        </span>
        <span className="block text-[12px] text-fg-muted">
          Be told when an agent finishes or needs you.
        </span>
      </span>
    </button>
  </fieldset>
  );
}

export function PreferencesTab({
  theme,
  onThemeChange,
  notificationsOn,
  onNotificationsChange,
}: {
  theme: ThemeChoice;
  onThemeChange: (choice: ThemeChoice) => void;
  notificationsOn: boolean;
  onNotificationsChange: () => void;
}) {
  return (
    <div className="space-y-4">
      <ThemeSetting theme={theme} onThemeChange={onThemeChange} />

      <SimpleInboxSetting />

      <PetPicker />

      <TriageSetting />

      <AgentLocationSetting />

      <UpdateSetting />

      <NotificationsSwitch notificationsOn={notificationsOn} onNotificationsChange={onNotificationsChange} />

      <DigestSetting />

      {/* How replies are written.
          
          Colour is not in here because a model cannot emit colour: the
          transcript already renders errors red and bold on its own. What the
          model can contribute is the emoji and the emphasis, so that is what
          this asks for, and the note says which sessions it reaches rather
          than implying it changes every agent. */}
      <ReplyStyleSetting />

      <TerseSetting />

      {/*
        The sign-ups toggle used to be here.

        It opened and closed local account creation, which no longer exists:
        people arrive through the company directory, and who may enter is
        decided by the email domain on a verified identity rather than by a
        switch in this dialog. A control that cannot change anything is worse
        than no control, so it is gone rather than disabled.
      */}
    </div>
  );
}

function Field({
  label,
  value,
  capitalize,
}: {
  label: string;
  value: string;
  capitalize?: boolean;
}) {
  return (
    <div>
      <p className="text-[12px] text-fg-muted">{label}</p>
      <p className={`text-[13px] text-fg ${capitalize ? 'capitalize' : ''}`}>{value}</p>
    </div>
  );
}

/**
 * The reply style toggle.
 *
 * Its own component with its own query, rather than another prop threaded
 * through three layers: nothing above this dialog needs to know the setting,
 * and the other preferences here are lifted only because the app itself acts
 * on them.
 *
 * Honest about its reach. jcode's protocol has no field for a system prompt,
 * so the only way to change how a jcode session writes would be to edit the
 * user's own AGENTS.md, which affects every session on the machine including
 * ones this app never opened. Saying "Claude Code sessions" is better than a
 * toggle that silently works for half of them.
 */
export function ReplyStyleSetting() {
  const queryClient = useQueryClient();
  const style = useQuery({ queryKey: ['reply-style'], queryFn: api.replyStyle });
  const save = useMutation({
    mutationFn: (expressive: boolean) => api.setReplyStyle(expressive),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['reply-style'] }),
  });

  // Hidden until the answer is known, rather than flashing "Off" and correcting
  // itself: a switch that moves on its own looks like something else changed it.
  if (!style.data) return null;
  const on = style.data.expressive;

  return (
    <fieldset className="border-t border-border/60 pt-3">
      <legend className="text-[13px] font-medium text-fg">Reply style</legend>
      <button
        type="button"
        role="switch"
        aria-checked={on}
        disabled={save.isPending}
        onClick={() => save.mutate(!on)}
        className="mt-1.5 flex w-full items-start gap-2 rounded-md border border-border px-2 py-1.5 text-left transition-colors hover:bg-bg-muted disabled:opacity-60"
      >
        <UIcon
          name={on ? 'solar:smile-circle-bold-duotone' : 'solar:document-text-bold-duotone'}
          size={16}
          className={on ? 'mt-0.5 text-brand-300' : 'mt-0.5 text-fg-muted'}
          aria-hidden
        />
        <span className="min-w-0">
          <span className="block text-[13px] text-fg">{on ? 'Expressive' : 'Plain'}</span>
          <span className="block text-[12px] text-fg-muted">
            {on
              ? 'Agents mark status lines with an emoji and bold the key finding.'
              : 'Agents write however they normally would.'}
          </span>
          {/* Named rather than implied: this instruction can only be attached
              where the runtime accepts one. */}
          <span className="mt-0.5 block text-[12px] text-fg-subtle">
            Claude Code sessions only. Errors are highlighted in every session
            regardless.
          </span>
        </span>
      </button>
      {save.isError && (
        <p className="mt-1 text-[12px] text-danger">{(save.error as Error).message}</p>
      )}
    </fieldset>
  );
}

/**
 * "Save tokens": agents write short, exact replies in every session started after it is switched on. The text it
 * adds is the same on every runtime (Claude Code as a system prompt, Codex and jcode ahead of the first prompt), so
 * unlike the reply style it is not limited to one of them.
 */
export function TerseSetting() {
  const queryClient = useQueryClient();
  const style = useQuery({ queryKey: ['reply-style'], queryFn: api.replyStyle });
  const save = useMutation({
    mutationFn: (terse: boolean) => api.setTerseStyle(terse),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['reply-style'] }),
  });
  if (!style.data) return null;
  const on = style.data.terse === true;
  return (
    <fieldset className="border-t border-border/60 pt-3" data-testid="terse-setting">
      <legend className="text-[13px] font-medium text-fg">Save tokens</legend>
      <button
        type="button"
        role="switch"
        aria-checked={on}
        disabled={save.isPending}
        data-testid="terse-switch"
        onClick={() => save.mutate(!on)}
        className="mt-1.5 flex w-full items-start gap-2 rounded-md border border-border px-2 py-1.5 text-left transition-colors hover:bg-bg-muted disabled:opacity-60"
      >
        <span className={`mt-0.5 h-4 w-7 shrink-0 rounded-full p-0.5 transition-colors ${on ? 'bg-brand-500' : 'bg-bg-muted ring-1 ring-border'}`} aria-hidden>
          <span className={`block h-3 w-3 rounded-full bg-white transition-transform ${on ? 'translate-x-3' : ''}`} />
        </span>
        <span className="min-w-0">
          <span className="block text-[13px] text-fg">{on ? 'On: short replies' : 'Off'}</span>
          <span className="block text-[12px] text-fg-muted">
            Agents drop filler and answer in as few words as stay complete. Code, commands, paths and errors are never shortened, and warnings stay in full. Applies to sessions you start after switching it on.
          </span>
        </span>
      </button>
      {save.isError && <p className="mt-1 text-[12px] text-danger">{(save.error as Error).message}</p>}
    </fieldset>
  );
}

/**
 * The Inbox triage agent (I2), on or off. On: new waiting items are read by
 * a model (your AI account, a few items per call) and get a one-line ask
 * and a suggestion. Nothing is done without your click either way.
 */
export function TriageSetting() {
  const queryClient = useQueryClient();
  const state = useQuery({ queryKey: ['triage-rules'], queryFn: api.triageRules, staleTime: 30_000, retry: 0 });
  const [local, setLocal] = useState(triageEnabled);
  const on = state.data?.enabled ?? local;
  const toggle = useMutation({
    mutationFn: (next: boolean) => api.setTriageEnabled(next),
    onMutate: (next) => {
      setTriageEnabled(next);
      setLocal(next);
    },
    onSettled: () => void queryClient.invalidateQueries({ queryKey: ['triage-rules'] }),
  });
  return (
    <fieldset className="border-t border-border/60 pt-3">
      <legend className="text-[13px] font-medium text-fg">Inbox triage</legend>
      <button
        type="button"
        role="switch"
        aria-checked={on}
        data-testid="triage-switch"
        onClick={() => toggle.mutate(!on)}
        className="mt-1.5 flex w-full items-start gap-2 rounded-md border border-border px-2 py-1.5 text-left transition-colors hover:bg-bg-muted"
      >
        <span className={`mt-0.5 h-4 w-7 shrink-0 rounded-full p-0.5 transition-colors ${on ? 'bg-brand-500' : 'bg-bg-muted ring-1 ring-border'}`} aria-hidden>
          <span className={`block h-3 w-3 rounded-full bg-white transition-transform ${on ? 'translate-x-3' : ''}`} />
        </span>
        <span className="min-w-0">
          <span className="block text-[13px] text-fg">Read new messages and suggest what to do</span>
          <span className="block text-[12px] text-fg-muted">
            After each sync, every waiting message gets a one-line ask, how urgent it is, and a suggestion (done, reply, hand to an agent). Uses your AI account, about one call per 10 messages. Only your routines act on their own.
          </span>
        </span>
      </button>
      <p className="mt-1.5 text-[12px] text-fg-muted" data-testid="triage-rules-moved">
        Standing orders (always mark done, ignore, snooze, make a task or hand to an agent) are <span className="text-fg">Routines</span> now: see Toolkit → Routines.
      </p>
    </fieldset>
  );
}

/** The Inbox's morning digest (D4): on by default, off here or from the card. */
export function DigestSetting() {
  const [off, setOff] = useState(() => digestOff());
  return (
    <fieldset className="border-t border-border/60 pt-3">
      <legend className="text-[13px] font-medium text-fg">Morning digest</legend>
      <button
        type="button"
        role="switch"
        aria-checked={!off}
        onClick={() => {
          setDigestOff(!off);
          setOff(!off);
        }}
        className="mt-1.5 flex w-full items-start gap-2 rounded-md border border-border px-2 py-1.5 text-left transition-colors hover:bg-bg-muted"
        data-testid="digest-setting"
      >
        <UIcon name="solar:sun-2-bold-duotone" size={16} className={off ? 'mt-0.5 text-fg-muted' : 'mt-0.5 text-warning'} aria-hidden />
        <span className="min-w-0">
          <span className="block text-[13px] text-fg">{off ? 'Off' : 'On'}</span>
          <span className="block text-[12px] text-fg-muted">Once a day, at the top of the Inbox: what came in overnight, what is urgent, and who owes you a reply.</span>
        </span>
      </button>
    </fieldset>
  );
}

/**
 * Preferences → Agents: where an agent runs when Switchboard starts it by itself (a hand-over, a routine, a session with
 * no folder). Empty means the Switchboard folder (~/.dispatch/local-trust), one new folder per task. The server refuses
 * the root of the disk and system folders, and says why, so this only shows what it answers.
 */
export function AgentLocationSetting() {
  const queryClient = useQueryClient();
  const [picking, setPicking] = useState(false);
  const [error, setError] = useState('');
  const state = useQuery({ queryKey: ['agent-location'], queryFn: api.agentLocation, staleTime: 15_000, retry: 0 });
  const save = useMutation({
    mutationFn: (dir: string) => api.setAgentLocation(dir),
    onSuccess: (next) => {
      setError('');
      setPicking(false);
      queryClient.setQueryData(['agent-location'], next);
    },
    onError: (err) => setError(err instanceof Error ? err.message : 'Could not save that.'),
  });
  const loc = state.data;
  if (!loc) return null;
  const chosen = loc.chosen;
  return (
    <fieldset className="border-t border-border/60 pt-3" data-testid="agent-location">
      <legend className="text-[13px] font-medium text-fg">Default agent location</legend>
      <p className="mt-1 text-[12px] text-fg-muted">
        Where an agent runs when Switchboard starts it for you and no folder was named.
      </p>
      <div className="mt-1.5 rounded-md border border-border px-2 py-1.5">
        <p className="truncate text-[13px] text-fg" title={chosen || loc.fallback} data-testid="agent-location-current">
          {chosen || loc.fallback || 'The Switchboard folder'}
        </p>
        <p className="text-[12px] text-fg-muted">
          {chosen ? 'Your choice.' : 'The Switchboard folder: a new folder for each task.'}
        </p>
        {loc.problem && (
          <p className="text-[12px] text-danger" role="alert">
            Not used: {loc.problem}. The Switchboard folder is used instead.
          </p>
        )}
      </div>
      {loc.editable ? (
        <div className="mt-1.5 flex gap-1.5">
          <button
            type="button"
            onClick={() => setPicking((v) => !v)}
            className="rounded-md border border-border px-2 py-1 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg"
          >
            {picking ? 'Close' : 'Choose a folder'}
          </button>
          {chosen && (
            <button
              type="button"
              onClick={() => save.mutate('')}
              className="rounded-md border border-border px-2 py-1 text-[12px] text-fg-muted transition-colors hover:bg-bg-muted hover:text-fg"
            >
              Use the Switchboard folder
            </button>
          )}
        </div>
      ) : (
        <p className="mt-1.5 text-[12px] text-fg-subtle">Only the person at the Mac can change this.</p>
      )}
      {picking && loc.editable && (
        <div className="mt-2 rounded-md border border-border/60 p-2">
          <FolderBrowser onChoose={(path) => save.mutate(path)} />
        </div>
      )}
      {error && (
        <p className="mt-1 text-[12px] text-danger" role="alert">
          {error}
        </p>
      )}
    </fieldset>
  );
}

/**
 * Simple Inbox, or everything. Simple is the default: the Inbox opens on what needs you, with Reply, Done and Hand to agent
 * in reach and the rest under More. Nothing is taken away by it; "Show everything" puts every view, tab and action back where
 * it was.
 */
/**
 * How an email opens: its designed HTML (the default) or the plain text that came with it. Remote images load only when
 * asked, whichever it is. If you keep switching a message to plain text, Switchboard asks once whether plain text should be the default.
 */
export function MailViewSetting() {
  const view = useMailView();
  return (
    <fieldset className="border-t border-border/60 pt-3" data-testid="mail-view-setting">
      <legend className="text-[13px] font-medium text-fg">Open email as</legend>
      <div role="radiogroup" aria-label="Open email as" className="mt-1.5 space-y-1">
        {([
          ['html', 'HTML', 'The message as it was designed. Pictures from the internet still load only when you ask.'],
          ['plain', 'Plain text', 'Just the words. The designed version is one click away. Switchboard asks once if you keep choosing plain text.'],
        ] as const).map(([value, label, hint]) => (
          <button
            key={value}
            type="button"
            role="radio"
            aria-checked={view === value}
            onClick={() => setMailView(value)}
            className={['flex w-full items-start gap-2 rounded-md border px-2 py-1.5 text-left transition-colors', view === value ? 'border-brand-500/50 bg-brand-500/10' : 'border-border hover:bg-bg-muted'].join(' ')}
            data-testid={`mail-view-${value}`}
          >
            <span className="min-w-0">
              <span className={`block text-[13px] ${view === value ? 'text-brand-300' : 'text-fg'}`}>{label}</span>
              <span className="block text-[12px] text-fg-muted">{hint}</span>
            </span>
          </button>
        ))}
      </div>
    </fieldset>
  );
}

export function SimpleInboxSetting() {
  const simple = useInboxSimple();
  return (
    <fieldset className="border-t border-border/60 pt-3" data-testid="simple-inbox-setting">
      <legend className="text-[13px] font-medium text-fg">Inbox layout</legend>
      <div role="radiogroup" aria-label="Inbox layout" className="mt-1.5 space-y-1">
        {([
          [true, 'Simple', 'What needs you, and Reply, Done and Hand to agent. Everything else is under More.'],
          [false, 'Show everything', 'Every view, tab and action in view, as before.'],
        ] as const).map(([value, label, hint]) => (
          <button
            key={label}
            type="button"
            role="radio"
            aria-checked={simple === value}
            onClick={() => setInboxSimple(value)}
            className={[
              'flex w-full items-start gap-2 rounded-md border px-2 py-1.5 text-left transition-colors',
              simple === value ? 'border-brand-500/50 bg-brand-500/10' : 'border-border hover:bg-bg-muted',
            ].join(' ')}
            data-testid={value ? 'inbox-layout-simple' : 'inbox-layout-everything'}
          >
            <span className="min-w-0">
              <span className={`block text-[13px] ${simple === value ? 'text-brand-300' : 'text-fg'}`}>{label}</span>
              <span className="block text-[12px] text-fg-muted">{hint}</span>
            </span>
          </button>
        ))}
      </div>
      {simple && (
        <button
          type="button"
          onClick={showInboxGuide}
          className="mt-2 text-[12.5px] text-brand-400 underline-offset-2 hover:underline"
          data-testid="show-inbox-guide"
        >
          Show the Inbox guide
        </button>
      )}
    </fieldset>
  );
}
