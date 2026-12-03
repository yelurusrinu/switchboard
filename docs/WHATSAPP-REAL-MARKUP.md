# What WhatsApp Web really renders (read from its own shipped code)

Checked 5 Nov 2026 by downloading WhatsApp Web's 715 script bundles (82 MB) and reading the components that draw the chat
list and a conversation. This is the shape `mac/whatsapp/reader.js` is written and tested against. It is NOT a signed-in
page: nothing here was seen on screen. If WhatsApp changes its page the reader reads no rows, and the connector says so.

Source: WhatsApp Web's shipped JS, fetched 5 Nov 2026 (715 bundles, 82 MB). Facts from the code, not from a signed-in page.

CONFIRMED (my reader's assumption matches the real source)
- Chat list container: id="pane-side"                                   (WAWebChatlist..., "pane-side")
- Conversation container: id="main"                                      (ConversationPanel)
- Message copy text: class "copyable-text" with data-pre-plain-text "[<time>] <name>: "   (CopyableDiv, k="["+S+"] "+L+": ")
- Message text class "selectable-text"                                   (WAWebCopyPasteSelectable)
- Chat-name text gets title="<name>" via EmojiText titlify (span title)  (title:props.titlify?V:void 0)
- Ticks in the PREVIEW exist for your own last message (WAWebChatMsgAck)

FOUND WRONG IN THE FIRST VERSION OF THE READER (fixed in 0.1.224, each with a test that fails without the fix)
1. Unread badge. The count is rendered inside a div aria-hidden="true" (icon-unread, UnreadCount). The "N unread messages"
   aria-label is on the count element only when its own ariaLabel is passed; the chat-list cell passes none, so the label
   is generated inside UnreadCount (count>0 -> "{n} unread messages") ... but that sits inside aria-hidden. My reader uses
   [aria-label*="unread"] and DOES find it only if the label is on a descendant. Counts >= 1000 render "1K+"; a muted chat
   dims; a marked-unread chat with no count renders a dot (UnreadCount count 0, label "Unread").
   -> RISK: unread parsed from text must handle "1K+", and "Unread" (no number) must count as 1.
2. Own-message ticks in the preview use testids "wds-ic-delivered" / "wds-ic-read" / "ic-schedule" (WAWebChatMsgAck), NOT
   "msg-check"/"msg-dblcheck"/"msg-time" (those exist only in the theme PREVIEW screen) and not "status-check". My reader's
   data-icon selectors would NEVER match -> fromMe always false -> a chat where I spoke last would stay "waiting on you".
   -> REAL BUG.
3. Sender prefix in groups: "<name>:\u00a0" (colon + NBSP) as two spans (author, then divider ":\xA0"), not a line ending with ":".
   My text walker splits by element: the author is one piece, the divider ":\u00a0" is another (trimmed to ":"). Handled only if
   a lone ":" piece is joined to the previous piece. Currently NOT: rest[0] would be "Ravi", rest[1] ":", rest[2] the text.
   -> REAL BUG (sender lost, text becomes "Ravi : KYC ..." or similar).
4. Your own last message in a group shows "You: " (author-text "You"); in a 1:1 there is no prefix, only the ticks.
5. Drafts: the preview shows "Draft:" + text. A draft is NOT a message from anyone; it must not become the preview/line.
6. Typing indicator: the preview line is replaced by "typing..." / "<name> is typing..." (ChatstateInfo, chatstateTyping). Must not
   be stored as the latest line.
7. Row wrapper: the row div has aria-label and title set (CellV2) and the list is role="grid" with rows role="row"
   under aria-label="Chat list" (WAWebChatlistPageNavigation uses '[aria-label="Chat list"] > [role="row"]'),
   NOT role="listitem". My selector accepts both, so it works; but the row's own title/aria-label may equal the chat name.
8. The chat name span has title=name, but the ROW div also has a title. Using span[title] first match is still the name. OK.
9. Media previews: the preview can be an icon + "Photo"/"Video"/"Voice message" text: fine as text.
10. Muted/pinned icons: aria-labels "Muted chat", "Pinned chat", "Starred chat" are ICONS inside the row. They appear in
    innerText order and would be picked up as text pieces if they carried text; they carry aria-label only, so they are not
    text. OK. But "Pinned chat"/"Muted chat" could be matched by my [aria-label*="unread"]? No.
11. The list is virtualised (FlatList): only visible rows exist in the DOM. A picked chat scrolled out of view is simply absent
    from this look. It must NOT be treated as "no news" for others or deleted. (The store keeps its last line, so OK, but the
    picker only lists names seen so far, which the connector says.)
12. Message rows in the open chat: messages have data-id on the row: "true_<chat>_<id>" (mine) / "false_<chat>_<id>" for others.
    (confirm) -- only 20 data-id hits; the message row data-id format was not confirmed in this pass.
