import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { describe, fromTask, idleSchedule, toTask } from "../ui/lib/schedule.js";
import { setLang, t } from "../ui/lib/i18n.js";

const fixture = (name) => JSON.parse(readFileSync(new URL(`fixtures/dsm/${name}`, import.meta.url), "utf8"));

// The contract's daily schedule as create receives it, made on 1 December 2026.
const created = {
  date_type: 0,
  date: "2026/12/1",
  week_day: "0,1,2,3,4,5,6",
  repeat_date: 1001,
  hour: 3,
  minute: 0,
  repeat_hour: 0,
  repeat_min: 0,
  last_work_hour: 3,
  monthly_week: [],
};
const daily = { kind: "weekly", days: [0, 1, 2, 3, 4, 5, 6], hour: 3, minute: 0 };
const december1 = new Date(2026, 11, 1, 15, 42);

test("fromTask reads get's schedule as days of the week and a time", () => {
  assert.deepEqual(fromTask(fixture("task-get.json").data.schedule), daily);
});

// T9-C4: DSM rewrites `date` to the creation day; the store configs are lists only after DSM's own editor.
test("fromTask depends neither on the date nor on the store configs", () => {
  const edited = {
    ...fixture("task-get.json").data.schedule,
    date: "2026/12/2",
    repeat_hour_store_config: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23],
    repeat_min_store_config: [1, 5, 10, 15, 20, 30],
  };
  assert.deepEqual(fromTask(edited), daily);
  const { date, repeat_hour_store_config, repeat_min_store_config, version, ...bare } = edited;
  assert.deepEqual(fromTask(bare), daily);
});

test("fromTask: some weekdays at another time", () => {
  assert.deepEqual(fromTask({ ...created, week_day: "3,1", hour: 22, minute: 5, last_work_hour: 22 }), {
    kind: "weekly",
    days: [1, 3],
    hour: 22,
    minute: 5,
  });
});

test("toTask of a weekly model is the contract's shape, dated now", () => {
  assert.deepEqual(toTask(daily, december1), created);
  assert.deepEqual(toTask({ kind: "weekly", days: [3, 1], hour: 22, minute: 5 }, new Date(2027, 0, 9)), {
    ...created,
    date: "2027/1/9",
    week_day: "1,3",
    hour: 22,
    minute: 5,
    last_work_hour: 22,
  });
});

test("toTask then fromTask gives the model back", () => {
  const model = { kind: "weekly", days: [0, 6], hour: 7, minute: 30 };
  assert.deepEqual(fromTask(toTask(model, december1)), model);
});

test("any other schedule is custom, and toTask returns it as it came", () => {
  for (const changed of [
    { repeat_hour: 2 },
    { repeat_min: 15 },
    { date_type: 1 },
    { week_day: "" },
    { week_day: "1,8" },
    { hour: 24 },
    { minute: "5" },
  ]) {
    const raw = { ...fixture("task-get.json").data.schedule, ...changed };
    const model = fromTask(raw);
    assert.deepEqual(model, { kind: "custom", raw }, JSON.stringify(changed));
    assert.equal(toTask(model, december1), raw);
  }
});

test("toTask refuses a weekly model that cannot run", () => {
  for (const changed of [{ days: [] }, { days: [7] }, { days: "0,1" }, { hour: 24 }, { minute: -1 }, { hour: 3.5 }]) {
    assert.throws(() => toTask({ ...daily, ...changed }, december1), Error, JSON.stringify(changed));
  }
  assert.throws(() => toTask({ kind: "monthly" }, december1), Error);
});

test("idleSchedule is the daily shape at 00:00", () => {
  assert.deepEqual(idleSchedule(december1), { ...created, hour: 0, minute: 0, last_work_hour: 0 });
});

test("describe: every day, some days, custom", () => {
  setLang("en");
  assert.equal(describe(daily, t), "Every day at 03:00");
  assert.equal(describe({ kind: "weekly", days: [3, 1], hour: 22, minute: 5 }, t), "Mon, Wed at 22:05");
  assert.equal(describe({ kind: "weekly", days: [0], hour: 0, minute: 0 }, t), "Sun at 00:00");
  assert.equal(describe({ kind: "custom", raw: { repeat_hour: 2 } }, t), "Custom schedule");
});

test("describe follows the language", () => {
  setLang("it");
  assert.equal(describe(daily, t), "Ogni giorno alle 03:00");
  assert.equal(describe({ kind: "weekly", days: [1, 3], hour: 22, minute: 5 }, t), "lun, mer alle 22:05");
  setLang("en");
});
