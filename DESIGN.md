---
name: Nexus
description: Neutral glass on black. The look of TwoBuds' mockup v2, which the owner approved, applied to an orchestrator's control room.
colors:
  ink-0: "#000000"
  ink-1: "#0b0b0d"
  ink-2: "rgb(255 255 255 / 0.065)"
  ink-3: "rgb(255 255 255 / 0.12)"
  ink-4: "rgb(255 255 255 / 0.10)"
  ink-5: "rgb(255 255 255 / 0.16)"
  ink-6: "#8e8e93"
  paper-dim: "#d1d1d6"
  paper: "#f5f5f7"
  ocre: "#f5f5f7"
  ocre-strong: "#ffffff"
  tijolo: "oklch(0.74 0.115 25)"
  glass-border: "rgb(255 255 255 / 0.11)"
  glass-float: "rgb(24 24 27 / 0.72)"
  mark-0: "oklch(0.88 0.012 250)"
  mark-1: "oklch(0.8 0.022 70)"
  mark-2: "oklch(0.7 0.014 240)"
  mark-3: "oklch(0.93 0.012 90)"
  mark-4: "oklch(0.66 0.024 50)"
  mark-5: "oklch(0.84 0.006 286)"
  mark-6: "oklch(0.58 0.012 250)"
  mark-7: "oklch(0.75 0.02 40)"
typography:
  family: "'Inter Variable', -apple-system, 'SF Pro Text', system-ui, sans-serif"
  mono: "'Martian Mono Variable', ui-monospace, 'SFMono-Regular', monospace"
  title: { fontSize: "1.75rem", lineHeight: "2.125rem", fontWeight: 700, letterSpacing: "-0.03em" }
  hero: { fontSize: "2.5rem", lineHeight: 1.05, fontWeight: 700, letterSpacing: "-0.04em" }
  body: { fontSize: "0.875rem", lineHeight: "1.25rem", fontWeight: 400 }
  label: { fontSize: "0.8125rem", lineHeight: "1rem", fontWeight: 500 }
  caption: { fontSize: "0.75rem", lineHeight: "1rem", fontWeight: 400 }
rounded:
  sm: "8px"
  md: "10px"
  lg: "12px"
  xl: "20px"
  card: "24px"
  3xl: "28px"
  4xl: "32px"
  full: "9999px"
glass:
  blur: "blur(30px) saturate(150%)"
  edge: "inset 0 1px 0 rgb(255 255 255 / 0.12), inset 0 -1px 0 rgb(255 255 255 / 0.03)"
  shadow-float: "0 24px 60px rgb(0 0 0 / 0.5)"
---

# Design System: Nexus

## Overview

**Creative North Star: "Glass on black, and almost no colour."**

The reference is a mockup of another of the owner's projects, which the owner called excellent and
asked to have in Nexus too (2026-12-11). Its first version, with colour, was
refused: "menos colorido". So Nexus is neutral and nearly monochrome: a black and graphite ground with
three soft grey lights far behind it, cards of translucent glass with a fine light border and round
corners, type in the manner of SF (Inter), large heavy titles with grey under them, pills for choices, a
white main button with black text, and a bar of glass that floats over the foot of a phone's screen.

It is still a tool used many times a day, often on a phone at night. The glass is a look, not a
decoration to be added: a page is a title, at most one line under it, and lists in cards.

**Key characteristics**
- What stands out is brighter, not coloured: white on grey on black. The one colour is a quiet red for
  what failed, is stuck or destroys.
- Every surface is glass (white at 6.5% to 12%) over the ground, never an opaque grey panel.
- Cards are round (24px), controls softly so (12px), and what is small is a pill.
- A title is 28px and 700; everything else is 14px, and grey when it is secondary.
- A state is a sign and a word, never a colour alone. The signs are drawn in white and grey.
- The marks of agents and people are greys, cool and warm: who is who shows by shape and lightness.

## Where it lives

Everything is in `web/src/index.css`: the `@theme` block and `:root` name the neutrals, the glass, the
radii, the shadows and the type, and the rules under them dress what floats (dialogs, side panels, the
menu) and what lists (tables) by their `data-slot`. A component asks for a token and never writes a
colour of its own. To change the look, change that file.

The names of the tokens come from the look before this one and were kept so that nothing had to be
renamed: `ink-*` is the dark and the glass over it, `paper` the light, `ocre` what stands out (now only
brighter), `tijolo` what stops.

## Colors

- **Ink 0** `#000`: what covers the page under a dialog, and text on white.
- **Ink 1** `#0b0b0d`: the ground. Over it, fixed, three radial greys (cool, warm, cool) and a veil.
- **Ink 2** white 6.5%: glass. A card, a received message, a row under the pointer.
- **Ink 3** white 12%: glass, lit. The chosen section of the settings, a current tab, fills.
- **Ink 4** white 10%: hairlines between rows.
- **Ink 5** white 16%: the border of a control.
- **Ink 6** `#8e8e93`: secondary text, labels, hints, the menu at rest.
- **Paper dim** `#d1d1d6`, **Paper** `#f5f5f7`: text. Paper is also the main button, the checked switch,
  a chosen pill and a message of your own, each with black text.
- **Tijolo**: a quiet red, for an error, something stuck, "reconectando", and the hover of a delete.

**The Brightness Rule.** Emphasis is a step of brightness: grey text, then white text, then a white
fill with black text. Never a hue.

**The One Red Rule.** Red appears only where something failed, is stuck or is about to be destroyed.

## Typography

Inter Variable with its optical size axis, falling back to the system's own (SF on Apple devices).
Martian Mono, narrowed to 85%, for ids, paths, code and logs.

- **Title** 28px, 700, -0.03em: one per page.
- **Hero** 40px, 700, -0.04em: the login.
- **Body** 14px: cells, the menu, buttons (500; 600 on the main one and on pills).
- **Label** 13px, 500, grey: the name of a section and of a table's column. Never capitals.
- **Caption** 12px: hints, the name of a column in a row's card on a phone.

## Shape, glass and depth

- **Card** (`glass`, `glass-list`, a table): glass fill, a 1px border of white at 11%, 24px corners, and
  an inner edge of light on top. A list in a card parts its rows with hairlines.
- **Floating glass** (`glass-float`, dialogs, side panels, the menus): a darker glass
  (graphite at 72%) that blurs what is behind it by 30px, with a soft shadow under it. Dialogs have 28px
  corners.
- **Over the canvas** there is no bar: the agents at the left, the tools at the foot, who else is there
  and what needs a person are pills and panes of floating glass, and nothing else covers it.
- **Controls**: 32px high and 12px round from 768px; 44px high for fingers. Inputs are glass with a
  border; the main button is white; an outline button is glass.
- **Pills**: choices in a form, filters, a browser's tabs, badges. The chosen one is white with black
  text, or lit glass where several may be on.

Blur is only on what floats: cards in the page are plain translucent fills, so that a long list costs
nothing to draw. A window has none either (`glass-window`): its page covers it, and there are many at
once. What moves with the canvas is moved by the graphics card (`data-gliding`), not painted again,
and what a window out of sight shows isn't drawn until it is near the screen (`content-visibility`).

## Layout

- Nexus has no pages. It is one canvas, which everyone shares; each thing one works with (an agent, a
  browser, a phone, an environment, the chat, the files) is a window on it, which shows the thing
  itself, and may take the whole screen. What is set, and not worked with, is in the settings, a dialog
  over the canvas with its sections at the left. Every address opens one or the other
  (`web/src/lib/places.ts`).
- On the canvas, what is dragged falls in line with what is near, 24px away from it. A named area is a
  tinted ground behind the windows that takes along what has its middle in it. A window is as high as
  what it shows if asked to; what is pinned doesn't move; a thin line ties an agent's window to those
  of what it uses. Whatever a person does there is undone with Ctrl+Z, and Ctrl+K goes to anything.
- The window of an agent is the conversation with it; its work and its memory are a tab away.
- Nothing is said twice. A window's bar has its name, so what is in it starts with one line: at the left
  what chooses or says what is shown, at the right the (i) and the actions (`WindowHead`). Every agent is
  in one window, Now; the control has only the machines they work with.
- What is turned on and off has one card (`UnitCard`), whatever it is: its picture, its name and how it
  is, its facts, the marks of who may use it, and its actions with the switch last.
- Under 768px: the agents are a row at the top, a window opens on the whole screen, and the settings'
  sections are a choice on top of them. A table's rows are cards, with the name of each column before
  its value; so they are on any screen where its columns don't fit, once its texts took more lines.
  Nothing scrolls sideways.
- What a page explains, its limits above all, is behind the (i) beside its title: a panel at the side
  on a wide screen, a drawer from the bottom on a phone.

## Do and don't

- Do put a list in a card and a title above it. Don't draw a panel inside a panel.
- Do use brightness for rank. Don't add a colour to tell two things apart: use a sign, a word or a shape.
- Do keep the switch last in a row and actions as icon buttons with a tooltip.
- Don't write a colour, a radius or a shadow in a component: name a token.
- Don't blur what doesn't float.
