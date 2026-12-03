import { PhoneBack } from '../lib/phoneBack';
import { SchedulesPage } from './Schedules';
import { TemplatesLibrary } from './Templates';
import { useState, type ReactNode } from 'react';
import { Button, Drawer, MarkdownView, Spinner, UIcon } from '@equal-work/ui';
import { useQuery } from '@tanstack/react-query';
import { api, type Memory, type Skill, type User } from '../lib/api';
import type { ThemeChoice } from '../lib/theme';
import { AccountTab, AgentLocationSetting, DigestSetting, MailViewSetting, NotificationsSwitch, ReplyStyleSetting, SimpleInboxSetting, TerseSetting, ThemeSetting, TriageSetting } from './SettingsDialog';
import { PetPicker } from './PetPicker';
import { UpdateSetting } from './NativeUpdater';
import { ConnectorsSection } from './Connectors';
import { KnowledgeSection } from './KnowledgeSection';
import { ShortcutGroups } from './KeyboardMap';
import { WritingSection } from './WritingSection';
import { GreetingsSection } from './GreetingsSection';
import { GroupsSection } from './GroupsSection';
import { DocsSection } from './Docs';
import { RoutinesSection } from './RoutinesSection';
import { PetMemorySection } from './PetMemorySection';
import { SignaturesSection } from './Signatures';
import { PhoneSection } from './PhoneSection';
import { SleepSection } from './SleepSection';
import { ActivitySection } from './Activity';
import { DictationSection } from './DictationSetup';
import { NotifySection } from './NotifySection';
import { AIAccessSection } from './AIAccess';
import { PrivacySection } from './Privacy';
import { JcodeSetup } from './JcodeSetup';
import { UsersTab } from './UsersTab';
import { TeamsTab } from './TeamsTab';
import { HubAdmin } from './HubAdmin';
import { MemoryReview } from './MemoryReview';
import { MemoryRow } from './MemoryRow';
import { GroupedLibraryList } from './LibraryList';

/**
 * The areas other than Sessions (ROADMAP N1, N2, N3).
 *
 * Each area is a left rail of sections and a main panel for the chosen one.
 * The rail replaces the session list in the left bar while the area is
 * showing; the main panel replaces the session pane. They reuse the panels
 * the Settings dialog used to hold, so nothing is re-implemented, only moved
 * out of a popup into a place.
 */

export interface AreaSection {
  id: string;
  label: string;
  icon: string;
  hint?: string;
  /** A heading the section starts (Admin: Access, System). */
  group?: string;
  render: () => ReactNode;
}

/**
 * The left-bar list of sections for an area.
 *
 * Sections carry a `group`. A group named in `foldable` is a fold: its header is a button, it starts shut, and what the person
 * did is remembered for that area. A shut group opens by itself when it holds the section being shown, so the bar never hides
 * where you are. Other groups are plain headings.
 */
export function AreaRail({
  title,
  sections,
  active,
  onSelect,
  foldable = [],
}: {
  title: string;
  sections: AreaSection[];
  active: string;
  onSelect: (id: string) => void;
  /** Groups that fold, shut until opened. */
  foldable?: string[];
}) {
  const storeKey = `dispatch.area-open.${title}`;
  const [opened, setOpened] = useState<Record<string, boolean>>(() => {
    try {
      return JSON.parse(localStorage.getItem(storeKey) ?? '{}') as Record<string, boolean>;
    } catch {
      return {};
    }
  });
  const toggle = (group: string, open: boolean) =>
    setOpened((cur) => {
      const next = { ...cur, [group]: open };
      try {
        localStorage.setItem(storeKey, JSON.stringify(next));
      } catch {
        /* not kept */
      }
      return next;
    });
  const activeGroup = sections.find((x) => x.id === active)?.group;
  const isOpen = (group: string) => !foldable.includes(group) || !!opened[group] || activeGroup === group;
  const button = (section: AreaSection) => {
    const selected = section.id === active;
    return (
      <button
        type="button"
        onClick={() => onSelect(section.id)}
        aria-current={selected ? 'page' : undefined}
        data-testid={`area-nav-${section.id}`}
        className={[
          'flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-[13px] transition-colors',
          selected ? 'bg-brand-500/10 text-fg' : 'text-fg-muted hover:bg-bg-muted hover:text-fg',
        ].join(' ')}
      >
        <UIcon name={section.icon} size={16} aria-hidden className={selected ? 'text-brand-400' : ''} />
        <span className="min-w-0 flex-1">
          <span className="block truncate">{section.label}</span>
          {section.hint && <span className="block truncate text-[11px] text-fg-subtle">{section.hint}</span>}
        </span>
      </button>
    );
  };
  // Consecutive sections of one group sit together under one heading.
  const blocks: { group: string; items: AreaSection[] }[] = [];
  for (const section of sections) {
    const group = section.group ?? '';
    const last = blocks[blocks.length - 1];
    if (last && last.group === group) last.items.push(section);
    else blocks.push({ group, items: [section] });
  }
  return (
    <nav aria-label={title} className="min-h-0 flex-1 overflow-y-auto px-2 pb-2 pt-1">
      <p className="px-2 pb-2 pt-1 text-[11px] font-medium uppercase tracking-wider text-fg-subtle">{title}</p>
      {blocks.map(({ group, items }, i) => {
        const fold = !!group && foldable.includes(group);
        const open = isOpen(group);
        return (
          <section key={`${group}-${i}`} data-testid={group ? `area-group-${group.toLowerCase().replace(/[^a-z0-9]+/g, '-')}` : undefined} data-open={fold ? String(open) : undefined}>
            {group &&
              (fold ? (
                <button
                  type="button"
                  onClick={() => toggle(group, !open)}
                  aria-expanded={open}
                  className={`flex w-full items-center gap-1.5 rounded px-2.5 pb-1 text-left text-[10.5px] font-medium uppercase tracking-wider text-fg-subtle hover:text-fg ${i ? 'pt-3' : ''}`}
                >
                  <UIcon name={open ? 'solar:alt-arrow-down-linear' : 'solar:alt-arrow-right-linear'} size={11} aria-hidden />
                  <span className="min-w-0 flex-1 truncate">{group}</span>
                </button>
              ) : (
                <p className={`px-2.5 pb-1 text-[10.5px] font-medium uppercase tracking-wider text-fg-subtle ${i ? 'pt-3' : ''}`}>{group}</p>
              ))}
            {open && <ul className="space-y-0.5">{items.map((section) => <li key={section.id}>{button(section)}</li>)}</ul>}
          </section>
        );
      })}
    </nav>
  );
}

/** The main panel for an area's chosen section. */
export function AreaPage({ section }: { section?: AreaSection }) {
  if (!section) return null;
  return (
    <div className="flex h-full min-h-0 flex-col" data-testid={`area-page-${section.id}`}>
      <header className="flex items-center gap-2 border-b border-border/70 px-6 pb-3 pt-4 max-md:px-3 max-md:pt-[calc(0.5rem+var(--inset-top))]" data-rail-clear>
        <PhoneBack />
        <UIcon name={section.icon} size={18} className="text-fg-muted" aria-hidden />
        <h1 className="text-[15px] font-semibold text-fg">{section.label}</h1>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto px-6 py-5">
        <div className="mx-auto max-w-3xl">{section.render()}</div>
      </div>
    </div>
  );
}

/** Picks the active section, falling back to the first. */
export function pickSection(sections: AreaSection[], id: string | null): AreaSection | undefined {
  return sections.find((s) => s.id === id) ?? sections[0];
}

/* ─────────────── Admin pieces (now sections of Preferences) ─────────────── */

function ServerStatus() {
  const diagnostics = useQuery({ queryKey: ['diagnostics'], queryFn: api.diagnostics, refetchInterval: 15_000 });
  const terminal = useQuery({ queryKey: ['terminal', 'status'], queryFn: api.terminalStatus, retry: false });
  if (diagnostics.isLoading) return <Spinner size="sm" label="Reading server status" />;
  const d = (diagnostics.data ?? {}) as {
    manager?: Record<string, unknown>;
    server?: Record<string, unknown>;
    harness?: Record<string, unknown>;
  };
  const rows: [string, ReactNode][] = [
    ['Manager version', String(d.manager?.version ?? 'unknown')],
    ['Platform', `${d.manager?.os ?? ''} / ${d.manager?.arch ?? ''}`],
    ['jcode', String((d.server as { jcodeVersion?: string })?.jcodeVersion ?? 'not connected')],
    ['Harness socket', <code key="s" className="text-[12px]">{String(d.harness?.socketPath ?? '')}</code>],
    ['Live connections', String(d.manager?.wsClients ?? 0)],
    [
      'Terminal sandbox',
      terminal.data?.confinement.available
        ? `On (${terminal.data.confinement.mechanism})`
        : terminal.data
          ? `Off${terminal.data.confinement.reason ? `: ${terminal.data.confinement.reason}` : ''}`
          : '…',
    ],
  ];
  return (
    <dl className="divide-y divide-border/60 rounded-lg border border-border/60">
      {rows.map(([label, value]) => (
        <div key={label} className="flex gap-4 px-4 py-2.5 text-[13px]">
          <dt className="w-40 shrink-0 text-fg-muted">{label}</dt>
          <dd className="min-w-0 flex-1 break-all text-fg">{value}</dd>
        </div>
      ))}
    </dl>
  );
}

/* ─────────────── People (super admin only) ─────────────── */

export function peopleSections(currentUserId?: string): AreaSection[] {
  return [
    {
      id: 'users',
      label: 'Users',
      icon: 'solar:users-group-rounded-bold-duotone',
      hint: 'Who can reach this Manager',
      render: () => <UsersTab currentUserId={currentUserId} />,
    },
    {
      id: 'teams',
      label: 'Teams',
      icon: 'solar:users-group-two-rounded-bold-duotone',
      hint: 'Who works together, on what',
      render: () => <TeamsTab />,
    },
    {
      id: 'hub',
      label: 'Hub',
      icon: 'solar:server-square-cloud-bold-duotone',
      hint: 'Who may sign in Macs here, and what they pulled',
      render: () => <HubAdmin />,
    },
  ];
}

/* ─────────────── Toolkit (everyone; the area id stays "library" in URLs, saved state and the pet's tools) ─────────────── */

export function librarySections({ desktop = false, onOpenSession }: { desktop?: boolean; onOpenSession?: (id: string) => void } = {}): AreaSection[] {
  // The Toolkit: what you open on purpose to get work done faster, most used first (Routines, then Groups, which sorts mail the
  // way Routines acts on it, then the prompts and the writing you reuse). What you set once and forget is in Preferences. The rest
  // is folded under Advanced.
  return [
    {
      id: 'routines',
      label: 'Routines',
      icon: 'solar:play-circle-bold-duotone',
      hint: 'When a new message arrives, an agent picks it up for you',
      render: () => <RoutinesSection />,
    },
    {
      id: 'groups',
      label: 'Groups',
      icon: 'solar:routing-2-bold-duotone',
      hint: 'What belongs in each Inbox group and sub-group, in your words, and what your pet learned from your moves',
      render: () => <GroupsSection />,
    },
    ...(desktop
      ? [
          {
            id: 'schedules',
            label: 'Schedules',
            icon: 'solar:alarm-bold-duotone',
            hint: 'Prompts that run on their own',
            render: () => <SchedulesPage onOpenSession={onOpenSession} />,
          },
        ]
      : []),
    {
      id: 'templates',
      label: 'Templates',
      icon: 'solar:document-text-bold-duotone',
      hint: 'Prompts you send often, with blanks to fill in',
      render: () => <TemplatesLibrary />,
    },
    {
      id: 'writing',
      label: 'Writing',
      icon: 'solar:pen-new-square-bold-duotone',
      hint: 'How drafts should sound: learned from your edits, yours to change',
      render: () => (
        <>
          <WritingSection />
          <div className="mt-5"><GreetingsSection /></div>
          <div className="mt-5"><SignaturesSection /></div>
        </>
      ),
    },
    {
      id: 'docs',
      label: 'Docs',
      icon: 'solar:document-text-bold-duotone',
      hint: 'Documents agents write for you, to keep and share',
      render: () => <DocsSection onOpenSession={onOpenSession} />,
    },
    {
      id: 'skills',
      label: 'Skills',
      icon: 'solar:magic-stick-3-bold-duotone',
      hint: 'Playbooks agents can run',
      group: LIBRARY_ADVANCED,
      render: () => <SkillsLibrary />,
    },
    {
      id: 'memory',
      label: 'Memory',
      icon: 'solar:notebook-bold-duotone',
      hint: 'What agents remember',
      group: LIBRARY_ADVANCED,
      render: () => <MemoryLibrary />,
    },
    {
      id: 'activity',
      label: 'Activity',
      icon: 'solar:history-bold-duotone',
      hint: 'What Sleep and the app changed, with a record of every change',
      group: LIBRARY_ADVANCED,
      render: () => <ActivitySection />,
    },
  ];
}

/** The folded group at the end of the Toolkit's left panel. */
export const LIBRARY_ADVANCED = 'Advanced';

const SOURCE_LABEL: Record<string, string> = { user: 'Yours', plugin: 'Plugin', project: 'Project' };

function SkillsLibrary() {
  const [open, setOpen] = useState<Skill | null>(null);
  return (
    <>
      <GroupedLibraryList<Skill>
        kind="skills"
        fetchGroups={api.librarySkillGroups}
        itemsOf={(g) => g.items ?? []}
        keyOf={(s) => s.path}
        filterPlaceholder="Filter skills"
        emptyText="No skills match."
        groupHint={(g) => `${SOURCE_LABEL[g.source ?? ''] ?? g.source ?? ''} · ${g.folder.replace(/^\/Users\/[^/]+/, '~')}`}
        intro={
          <p className="text-[13px] text-fg-muted">
            Skills available to every session, grouped by the folder they are installed in. A project can add its own in{' '}
            <code>.claude/skills</code> or <code>.jcode/skills</code>; those appear in that session&apos;s <code>/</code> menu.
            Type <code>/name</code> in a message to run one.
          </p>
        }
        renderItem={(skill) => (
          <button
            type="button"
            onClick={() => setOpen(skill)}
            className="flex w-full items-start gap-3 px-4 py-2.5 text-left hover:bg-bg-subtle/50"
          >
            <code className="shrink-0 pt-0.5 text-[13px] text-brand-400">/{skill.name}</code>
            <span className="min-w-0 flex-1 text-[13px] text-fg-muted">{skill.description}</span>
          </button>
        )}
      />
      <Drawer open={open !== null} onClose={() => setOpen(null)} title={open ? `/${open.name}` : ''} size="lg">
        {open && <SkillFile skill={open} />}
      </Drawer>
    </>
  );
}

function MemoryLibrary() {
  const [reviewing, setReviewing] = useState(false);
  return (
    <>
      <GroupedLibraryList<Memory>
        kind="memories"
        fetchGroups={api.libraryMemoryGroups}
        itemsOf={(g) => g.memories ?? []}
        keyOf={(m) => m.id}
        filterPlaceholder="Filter memories"
        emptyText="No memories match."
        groupHint={(g) => (g.folder ? g.folder.replace(/^\/Users\/[^/]+/, '~') : g.label === 'Global' ? 'Applies in every folder' : 'Folder not found on this machine')}
        intro={
          <div className="flex items-start gap-3">
            <p className="min-w-0 flex-1 text-[13px] text-fg-muted">
              What agents remember, grouped by the folder each memory belongs to. Most used first within a folder.
            </p>
            <button
              type="button"
              onClick={() => setReviewing(true)}
              className="shrink-0 rounded-lg border border-border px-2.5 py-1 text-[12px] text-fg-muted hover:text-fg"
            >
              Review duplicates
            </button>
          </div>
        }
        renderItem={(memory) => (
          <div className="px-3 py-1">
            <MemoryRow memory={memory} />
          </div>
        )}
      />
      <Drawer open={reviewing} onClose={() => setReviewing(false)} title="Review memory" size="lg">
        {reviewing && <MemoryReview onClose={() => setReviewing(false)} />}
      </Drawer>
    </>
  );
}

function SkillFile({ skill }: { skill: Skill }) {
  const file = useQuery({ queryKey: ['skill-file', skill.path], queryFn: () => api.skillFile(skill.path) });
  return (
    <div className="space-y-2">
      <p className="break-all font-mono text-[11px] text-fg-subtle">{skill.path}</p>
      {file.isLoading ? (
        <Spinner size="sm" />
      ) : file.data ? (
        <MarkdownView source={file.data.content} className="md-compact" />
      ) : (
        <p className="text-[13px] text-fg-muted">{skill.description}</p>
      )}
    </div>
  );
}

/* ─────────────── Preferences (everyone) ─────────────── */

export type PreferencesSection =
  | 'appearance' | 'updates' | 'account'
  | 'connectors' | 'inbox' | 'notifications'
  | 'agents' | 'ai'
  | 'pet'
  | 'privacy'
  | 'dictation' | 'phone' | 'shortcuts'
  | 'users' | 'teams' | 'hub' | 'runtimes' | 'server';

/** The groups of the Preferences left panel, in order: what a person looks for, by what they are doing. */
export const PREF_GROUPS = {
  you: 'You',
  mail: 'Inbox and mail',
  agents: 'Agents and AI',
  pet: 'Your pet',
  privacy: 'Privacy',
  devices: 'This Mac and devices',
  admin: 'Admin',
} as const;

export interface PreferencesContext {
  user?: User;
  theme: ThemeChoice;
  onThemeChange: (choice: ThemeChoice) => void;
  notificationsOn: boolean;
  onNotificationsChange: () => void;
  onSignOut: () => void;
  /** The Mac app (local trust): there are no other people to manage, so Users and Teams are not shown. */
  desktop: boolean;
  isAdmin: boolean;
  isSuperAdmin: boolean;
}

/**
 * Preferences, as an area like the Toolkit: sections on the left, the chosen one in the middle. Every setting that was in the
 * old dialog is here, placed where a person would look for it. The old "General" held the theme, the Inbox layout, the pet, the
 * agent folder, updates, notifications, the morning digest, reply style and more, so it is split by what each one is about.
 */
export function preferencesSections(c: PreferencesContext): AreaSection[] {
  const sections: AreaSection[] = [
    {
      id: 'appearance',
      label: 'Appearance',
      icon: 'solar:palette-bold-duotone',
      hint: 'Theme, and how the Inbox is laid out',
      group: PREF_GROUPS.you,
      render: () => (
        <div className="space-y-4">
          <ThemeSetting theme={c.theme} onThemeChange={c.onThemeChange} />
          <SimpleInboxSetting />
        </div>
      ),
    },
    {
      id: 'updates',
      label: 'Updates',
      icon: 'solar:download-minimalistic-bold-duotone',
      hint: 'The version you run, and Check for updates',
      group: PREF_GROUPS.you,
      render: () => <UpdateSetting />,
    },
    {
      id: 'account',
      label: 'Account',
      icon: 'solar:user-circle-bold-duotone',
      hint: 'Who you are signed in as',
      group: PREF_GROUPS.you,
      render: () => (
        <div className="space-y-5">
          <AccountTab user={c.user} />
          <div className="border-t border-border/60 pt-4">
            <Button size="sm" variant="outline" onClick={c.onSignOut} data-testid="pref-sign-out">
              <UIcon name="solar:logout-2-bold-duotone" size={15} aria-hidden />
              Sign out
            </Button>
          </div>
        </div>
      ),
    },
    {
      id: 'connectors',
      label: 'Connectors',
      icon: 'solar:plug-circle-bold-duotone',
      hint: 'Your accounts (Gmail, Slack, Outlook, Teams, GitHub, Freshdesk) and what the Inbox pulls in',
      group: PREF_GROUPS.mail,
      render: () => (
        <div id="connectors">
          <ConnectorsSection />
        </div>
      ),
    },
    {
      id: 'inbox',
      label: 'Inbox',
      icon: 'solar:inbox-bold-duotone',
      hint: 'How mail opens, the morning digest, and the AI read of each message',
      group: PREF_GROUPS.mail,
      render: () => (
        <div className="space-y-4">
          <MailViewSetting />
          <DigestSetting />
          <TriageSetting />
        </div>
      ),
    },
    {
      id: 'notifications',
      label: 'Notifications',
      icon: 'solar:bell-bing-bold-duotone',
      hint: 'Which new messages tell you, per account; people who always do; quiet hours',
      group: PREF_GROUPS.mail,
      render: () => (
        <div className="space-y-5">
          <NotificationsSwitch notificationsOn={c.notificationsOn} onNotificationsChange={c.onNotificationsChange} />
          <NotifySection />
        </div>
      ),
    },
    {
      id: 'agents',
      label: 'Agents',
      icon: 'solar:magic-stick-3-bold-duotone',
      hint: 'Where new agents work, and how their replies are written',
      group: PREF_GROUPS.agents,
      render: () => (
        <div className="space-y-4">
          <AgentLocationSetting />
          <ReplyStyleSetting />
          <TerseSetting />
        </div>
      ),
    },
    {
      id: 'ai',
      label: 'AI access',
      icon: 'solar:shield-keyhole-bold-duotone',
      hint: 'What the assistant, your agents and other AI apps may do here',
      group: PREF_GROUPS.agents,
      render: () => (
        <>
          <AIAccessSection />
          <KnowledgeSection />
        </>
      ),
    },
    {
      id: 'pet',
      label: 'Your pet',
      icon: 'solar:ghost-smile-bold-duotone',
      hint: 'Which pet, what it remembers about you, and Sleep: yours to read, change or forget',
      group: PREF_GROUPS.pet,
      render: () => (
        <>
          <PetPicker />
          <div className="mt-6"><PetMemorySection /></div>
          <div className="mt-6"><SleepSection /></div>
        </>
      ),
    },
    {
      id: 'privacy',
      label: 'Privacy',
      icon: 'solar:lock-keyhole-bold-duotone',
      hint: 'What stays on this Mac, for how long, and which accounts AI may read',
      group: PREF_GROUPS.privacy,
      render: () => <PrivacySection />,
    },
    {
      id: 'dictation',
      label: 'Dictation',
      icon: 'solar:microphone-3-bold-duotone',
      hint: 'Talk instead of typing: installed for you, on this Mac',
      group: PREF_GROUPS.devices,
      render: () => <DictationSection />,
    },
    {
      id: 'phone',
      label: 'Phone',
      icon: 'solar:smartphone-bold-duotone',
      hint: 'Use Switchboard on your phone: pair with a QR code',
      group: PREF_GROUPS.devices,
      render: () => <PhoneSection />,
    },
    {
      id: 'shortcuts',
      label: 'Keyboard shortcuts',
      icon: 'solar:keyboard-bold-duotone',
      hint: 'Every shortcut, grouped by where it works. Press ? anywhere for this list.',
      group: PREF_GROUPS.devices,
      render: () => <ShortcutGroups />,
    },
  ];
  // Admin: for the people who run a shared Switchboard. People and teams are about other people, which a Mac app has none of.
  if (c.isAdmin) {
    if (c.isSuperAdmin && !c.desktop) {
      for (const s of peopleSections(c.user?.id)) sections.push({ ...s, group: PREF_GROUPS.admin });
    }
    if (c.isSuperAdmin) {
      sections.push({
        id: 'runtimes',
        label: 'AI Providers',
        icon: 'solar:cpu-bolt-bold-duotone',
        hint: 'jcode, Claude Code, Codex, sign-in',
        group: PREF_GROUPS.admin,
        render: () => <JcodeSetup />,
      });
    }
    sections.push({
      id: 'server',
      label: 'Server',
      icon: 'solar:server-square-bold-duotone',
      hint: 'Version, connection, sandbox',
      group: PREF_GROUPS.admin,
      render: () => <ServerStatus />,
    });
  }
  return sections;
}
