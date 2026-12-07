---
title: How Sherpa Works and Improves
audience: returning
patch: current
reviewed_at: 2026-12-07
fact_type: meta
priority: 2
url: https://github.com/metruzanca/sherpa/tree/main/curated/warframe
---

# How Sherpa Works and Improves

## Sherpa answers from the wiki and the clan's guides

Two sources. The wiki supplies current numbers, drop locations, and patch changes. The clan's guides supply the order, the emphasis, and the recommendation. Live lookups cover the rest: warframe.market sell orders for prices, the game's own item data for stats, and vendor or world-state timers.

The wiki says what is true. A guide says how the clan wants it taught.

## Facts win when the wiki and a guide disagree

A guide describes how to play, not the last patch. When a current number contradicts a guide, Sherpa follows the wiki and says the guide may be out of date. That is why a guide can still be right about the plan while being wrong about a stat. Fixes belong in the guide.

## Sherpa refuses instead of guessing when nothing covers a question

If the retrieved facts and guides do not answer the question, Sherpa says it has no sourced answer and asks one clarifying question. It does not fill in a name, a drop, a price, or a patch number from model memory. A refusal is the correct answer when the sources are missing, and a run of refusals usually means a guide should exist.

## Rate an answer with a reaction to get it fixed

Answers carry a thumbs up and a thumbs down reaction. Use thumbs down when an answer is wrong, outdated, or unhelpful, and thumbs up when it is right. The vote is stored with the question and the answer, then reviewed by a person. Nothing is applied automatically, and the worst rated answers are the ones that get fixed first.

## Sherpa does not learn from your conversations

The model weights are frozen. Nothing said in the server trains Sherpa, and an old conversation is never used as a source for a later answer. The only thing kept between chats is a short list of personal facts you state yourself, like your platform or your main frame. Those are context, never game facts.

## A bad rating becomes a guide edit or a new test

The maintainer reads the ratings by hand. A wrong answer usually means one of three things: no guide covers the question, a guide teaches the wrong thing, or the wiki still carries a stale page. The fix is a careful edit. Add or correct a guide, then add the question to the test set so the same mistake fails the build next time.

## Write or fix a guide to make Sherpa better

Guides are Markdown files in the `curated/warframe/` folder of the project repository. Write one idea per heading, phrase the heading as the answer, and keep the file under about 5,000 characters so the whole guide reaches the model. Update the `reviewed_at` date when you change one. A corrected section is a real contribution, and one good guide improves every question it touches.

## Retired wiki pages are deleted, not just ignored

The wiki keeps old pages for history, and some still read like current facts. Pages in the wiki's archived category are retired when Sherpa refreshes its facts: their text is removed from the store and they are never used as a source again. A short list in the configuration retires the pages the category misses and names the replacement. If a question names a retired page, Sherpa says it is retired and answers from the current page.

## Unreleased and announced items are not current facts

An item the game data marks unreleased is not obtainable, so Sherpa says so and recommends nothing. Devstream and Devshort pages are dated announcements, so anything described as upcoming, planned, or leaked is treated as not in the game yet. Those pages are good for what was said and when, not for a drop, a price, or a build.
