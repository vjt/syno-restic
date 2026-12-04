// A task's schedule: days of the week and a time, or anything else Task Scheduler holds, kept as it is
// (Decision 10). The shape sent to DSM is the contract's daily schedule; `date` and the store configs that `get`
// returns are DSM's (it rewrites the first, and the second are null on a task created through the API), so nothing
// here reads them.

const EVERY_DAY = [0, 1, 2, 3, 4, 5, 6];

const isInt = (v, min, max) => Number.isInteger(v) && v >= min && v <= max;
const sorted = (days) => [...new Set(days)].sort((a, b) => a - b);

/** A weekly model that can be written: at least one day of 0-6, an hour and a minute. */
export function isWeekly(model) {
  return (
    model?.kind === "weekly" &&
    Array.isArray(model.days) &&
    model.days.length > 0 &&
    model.days.every((d) => isInt(d, 0, 6)) &&
    isInt(model.hour, 0, 23) &&
    isInt(model.minute, 0, 59)
  );
}

/** `{kind: "weekly", days (0 = Sunday), hour, minute}` when the task runs once a day on some weekdays, else custom. */
export function fromTask(schedule) {
  const s = schedule ?? {};
  if (s.date_type === 0 && s.repeat_hour === 0 && s.repeat_min === 0 && /^[0-6](,[0-6])*$/.test(s.week_day)) {
    const model = { kind: "weekly", days: sorted(s.week_day.split(",").map(Number)), hour: s.hour, minute: s.minute };
    if (isWeekly(model)) return model;
  }
  return { kind: "custom", raw: schedule };
}

/** The schedule for `create` or `set`: a weekly model in the contract's shape dated `now`, a custom one as it came. */
export function toTask(model, now) {
  if (model?.kind === "custom") return model.raw;
  if (!isWeekly(model)) throw new Error(`not a schedule: ${JSON.stringify(model)}`);
  return {
    date_type: 0,
    date: `${now.getFullYear()}/${now.getMonth() + 1}/${now.getDate()}`,
    week_day: sorted(model.days).join(","),
    repeat_date: 1001,
    hour: model.hour,
    minute: model.minute,
    repeat_hour: 0,
    repeat_min: 0,
    last_work_hour: model.hour,
    monthly_week: [],
  };
}

/** A schedule for a one-off task, which stays disabled: the daily shape at 00:00. */
export function idleSchedule(now) {
  return toTask({ kind: "weekly", days: EVERY_DAY, hour: 0, minute: 0 }, now);
}

const pad = (n) => String(n).padStart(2, "0");

/** «Every day at 03:00», «Mon, Wed at 22:05», or «Custom schedule». */
export function describe(model, t) {
  if (model.kind !== "weekly") return t("schedule.custom");
  const time = `${pad(model.hour)}:${pad(model.minute)}`;
  const days = sorted(model.days);
  if (days.length === EVERY_DAY.length) return t("schedule.every_day", { time });
  return t("schedule.days", { days: days.map((d) => t(`day.${d}`)).join(", "), time });
}
