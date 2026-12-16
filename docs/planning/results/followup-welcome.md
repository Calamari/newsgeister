# Follow-up – Welcome for new readers: result

## What was built

- The stream of a person who follows no source (paused ones count as followed) shows a **welcome** instead of the empty state: the empty news stand with its ghost, "Welcome to NewsGeister", a question, and two cards:
  - **I know what I want to read** → Add a source (`/sources/add`).
  - **Show me what others read** → Browse the catalogue (`/sources/catalogue`), the primary button: the catalogue is the easier start. It names three popular sources once the catalogue has three with enough readers (`SuggestedSources`, as on the Sources page); before that it names none.
- With sources but nothing new, the stream keeps "Nothing new yet".

## New components, for review

- `Welcome` (`components/Welcome.tsx`): composed from `Card`, `Button` and the empty state's news stand (`EmptyStand`, now exported). On `/dev/components`. Screenshots: `followup-welcome/welcome-desktop.png`, `followup-welcome/welcome-desktop-de.png`, `followup-welcome/welcome-phone.png`.
