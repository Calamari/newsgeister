The frame of every signed-in screen: header with the logo and the person's handle, sidebar on the left, the screen in `main`.

- You provide: `handle`, `visibility` ("Public feed" or "Private feed"), a `SideNav` as `nav`, and the screen as children.
- One AppShell per page. Never nest it and never restyle its ground: the page is `ground`, content sits on `surface` cards.
- Content is at most `shell-max` wide. Below about 800px the sidebar stacks above the content by itself; do not add a hamburger menu.
- The first child of `main` is always a `PageHeader`.
