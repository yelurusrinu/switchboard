import { activeAssistantProvider, assistantActions } from './assistant';
import { recordUtterance } from './useVoice';
import { toolSpec } from './tools';
import { hasToolTwin, runToolTwin } from './pageActionTools';

/**
 * The Mac app's floating pet is the assistant (chat and voice). It lives in
 * its own small window, so it reaches this window's page through the shell:
 *
 *   __assistantSnapshot()  what is on screen here: page, focus, context and
 *                          the actions the page offers (descriptions only)
 *   __assistantRun(t, p)   run one of those actions with the page's own
 *                          handler, after the user said yes in the pet
 *
 * The pet sends the snapshot with each question, so answers are about what
 * is open here, exactly as the in-window assistant was.
 */

type Bridge = { petChat?: { postMessage: (m: unknown) => void } };

function handlers(): Bridge | undefined {
  return (window as unknown as { webkit?: { messageHandlers?: Bridge } }).webkit?.messageHandlers;
}

/** True in the Mac app, where the floating pet does the chatting. */
export function petAssistant(): boolean {
  return !!handlers()?.petChat;
}

/** Open the pet's chat (voice: start listening at once). */
export function openPetChat(voice = false) {
  try {
    handlers()?.petChat?.postMessage({ voice });
  } catch {
    /* not in the Mac app */
  }
}

export interface AssistantSnapshot {
  page: string;
  focus?: string;
  suggestions?: string[];
  context: unknown;
  actions: { type: string; description: string; params?: Record<string, string>; confirm?: boolean; hasForm?: boolean }[];
}

export function installAssistantBridge() {
  const w = window as unknown as {
    __assistantSnapshot?: () => AssistantSnapshot;
    __assistantRun?: (type: string, params: Record<string, unknown>) => Promise<string>;
  };
  w.__assistantSnapshot = () => {
    const p = activeAssistantProvider();
    let context: unknown = null;
    try {
      context = p?.context() ?? null;
    } catch {
      context = null;
    }
    return {
      page: p?.page ?? 'Switchboard',
      focus: p?.focus?.(),
      suggestions: p?.suggestions,
      context,
      actions: assistantActions(p).map((a) => ({ type: a.type, description: a.description, params: a.params, confirm: a.confirm, hasForm: !!a.form })),
    };
  };
  w.__assistantRun = async (type, params) => {
    const a = assistantActions(activeAssistantProvider()).find((x) => x.type === type) ?? toolSpec(type);
    if (!a && hasToolTwin(type)) {
      // The pet wrote this for a page that is not open now. The same work is a server tool: your yes is the
      // approval, so it runs from here instead of failing on where you happen to be.
      return runToolTwin(type, params ?? {});
    }
    if (!a) {
      // Only what is about the screen itself reaches here (open this message, change the layout...).
      throw new Error(
        type === 'session.draft'
          ? 'This was written for a session page that is not open any more. Open that session and approve it there, or ask the pet to send it to the agent directly.'
          : 'That belongs to a page that is not open in Switchboard now. Go back to it and approve it there, or ask the pet again from here.',
      );
    }
    return a.run(params ?? {});
  };
  // Talk from the pet: the main window listens (its microphone works; the
  // pet's panel hears silence), one utterance at a time, and hands back the
  // words. __assistantListenStop ends the current one early (End).
  const ww = w as unknown as { __assistantListen?: () => Promise<string>; __assistantListenStop?: () => void };
  let listening = false;
  ww.__assistantListen = async () => {
    listening = true;
    try {
      return await recordUtterance(() => listening);
    } finally {
      listening = false;
    }
  };
  ww.__assistantListenStop = () => void (listening = false);
  return () => {
    delete w.__assistantSnapshot;
    delete w.__assistantRun;
    delete ww.__assistantListen;
    delete ww.__assistantListenStop;
  };
}
