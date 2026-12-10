For each signal, a bar for one group and a dark tick for a reference group, with both numbers written out. With `preference` on a row it also carries a round handle the person drags to set their own limit for that signal.

- You provide: `rows` with `signal`, `value` and `reference`, plus the two labels ("you read", "all arrivals").
- Use to show how what a person reads differs from everything that arrived. The bar takes the signal's colour, the tick is `ink`.
- To let people set their preferences here, give each row a `preference` (1 to 100) and pass `onPreferenceChange`. The handle sets the same limits as the ranking sliders in Settings, so read and write the same values. Facts is a lower limit (stories below it are hidden); Hype and AI are upper limits (stories above are turned down or hidden). The shaded part of the bar is what the limit removes.
- The limit's number is always written in the row's text. The handle works with the pointer and with the arrow keys. Without `onPreferenceChange` the handles are shown but fixed.
- Save a dragged limit the same way Settings does, and say in one sentence nearby what the limits now do.
