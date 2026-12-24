#!/usr/bin/env python3
"""Works out known results for savings, apart from the program.

It uses exact fractions and goes through every single day in the simplest
way, so it shares no code and no method with the Go package. After a change:

    python3 testdata/known_savings.py > testdata/known_savings.json
"""
import calendar
import json
import random
from datetime import date, timedelta
from fractions import Fraction as F

DAY = timedelta(1)


def cents(x, places=2, even=False):
    """Rounds once, from the exact value."""
    scaled = abs(F(x)) * 10**places
    low = scaled.numerator // scaled.denominator
    rest = scaled - low
    if rest > F(1, 2) or rest == F(1, 2) and (not even or low % 2 == 1):
        low += 1
    return F(low if x >= 0 else -low, 10**places)


def text(x, places=2):
    s = f"{int(abs(x) * 10**places):0{places + 1}d}"
    s = s[:-places] + "." + s[-places:] if places else s
    return "-" + s if x < 0 else s


def months_after(d, n):
    y, m = divmod(d.year * 12 + d.month - 1 + n, 12)
    return date(y, m + 1, min(d.day, calendar.monthrange(y, m + 1)[1]))


def part_of_year(d, rule):
    """The part of a year that the day after d is away from d."""
    if rule.get("EvenMonths"):
        e = d + DAY
        return F(360 * (e.year - d.year) + 30 * (e.month - d.month) + min(e.day, 30) - min(d.day, 30), 360)
    if rule["YearDays"]:
        return F(1, rule["YearDays"])
    return F(1, 366 if calendar.isleap(d.year) else 365)


def a_year_earns(balance, rule):
    """Interest of one whole year on a balance."""
    if balance < F(rule.get("Least", "0")):
        return F(0)
    bands = [(F(b["From"]), F(b["Rate"])) for b in rule["Bands"]]
    if not rule.get("InParts"):
        return balance * [r for f, r in bands if f <= balance][-1] / 100
    tops = [f for f, _ in bands[1:]] + [None]
    return sum((min(balance, t) if t is not None else balance) * r / 100 - f * r / 100
               for (f, r), t in zip(bands, tops) if balance > f)


def period_over(kind, began, now, rule):
    size = {"daily": 0, "monthly": 1, "quarterly": 3, "yearly": 12, "end": None}[kind]
    if size == 0:
        return True
    if size is None:
        return False
    if rule.get("Calendar"):
        return now.day == 1 and (now.month - 1) % size == 0
    return any(months_after(began, n) == now for n in range(size, 1200, size) if months_after(began, n) <= now)


def account(rule, first, until, movements, close=False):
    """Every day of an account. Gives postings, the balance, what is waiting and what each day added."""
    places, even = rule["Rounding"]["Decimals"], rule["Rounding"].get("HalfEven", False)
    balance, inside, days, overdrawn = F(0), F(0), [], F(0)
    postings, added, before = [], [], F(0)
    d = first
    while d < until:
        balance += sum(F(m["Amount"]) for m in movements if m["Date"] == str(d))
        saved = max(balance, F(0))
        days.append((saved, part_of_year(d, rule)))
        overdrawn += (saved - balance) * F(rule.get("OverdraftRate", "0")) / 100 * part_of_year(d, rule)
        d += DAY
        time = sum(t for _, t in days)

        def of(b, t):
            return a_year_earns_with(b, inside, rule) * t
        if rule["Basis"] == "daily":
            waiting = sum(of(b, t) for b, t in days)
        elif rule["Basis"] == "average":
            waiting = of(sum(b * t for b, t in days) / time, time) if time else F(0)
        else:
            waiting = of(min(b for b, _ in days), time)
        if period_over(rule["Compounded"], first, d, rule):
            inside, waiting, days = inside + waiting, F(0), []
        total = cents(inside + waiting, places, even)
        added.append(total - before)
        before = total
        if period_over(rule["Posted"], first, d, rule) or close and d == until:
            taxes = [cents(total * F(t) / 100, places, even) for t in rule.get("Taxes", [])]
            charged = cents(overdrawn, places, even)
            balance += (F(0) if rule.get("PaidOut") else total - sum(taxes)) - charged
            postings.append({"Date": str(d), "Interest": text(total, places), "Taxes": [text(t, places) for t in taxes],
                             "Overdraft": text(charged, places), "Balance": text(balance, places)})
            inside, days, overdrawn, before = F(0), [], F(0), F(0)
    return postings, balance, before, added


def a_year_earns_with(balance, inside, rule):
    if balance < F(rule.get("Least", "0")):
        return F(0)
    return a_year_earns(balance + inside, {**rule, "Least": "0"})


def rule(rate="7", **more):
    r = {"Bands": [{"From": "0", "Rate": rate}], "Basis": "daily", "Compounded": "monthly", "Posted": "monthly", "YearDays": 365, "Rounding": {"Decimals": 2}}
    r.update(more)
    return r


def moves(*list_):
    return [{"Date": d, "Amount": a} for d, a in list_]


def case(name, r, first, until, movements):
    postings, balance, waiting, _ = account(r, date.fromisoformat(first), date.fromisoformat(until), movements)
    p = r["Rounding"]["Decimals"]
    return {"Name": name, "Rule": r, "First": first, "Until": until, "Movements": movements, "Postings": postings,
            "Balance": text(balance, p), "Waiting": text(waiting, p)}


BUSY = moves(("2026-01-05", "12000"), ("2026-01-20", "-3500.75"), ("2026-02-11", "800"), ("2026-02-28", "-9000"), ("2026-03-02", "25000.40"), ("2026-05-31", "-20000"))
BANDS = [{"From": "0", "Rate": "4"}, {"From": "5000", "Rate": "6"}, {"From": "20000", "Rate": "7.5"}]


def statements():
    c = lambda name, **more: case(name, rule(**more), "2026-01-05", "2026-07-01", BUSY)
    out = [
        c("17.1 daily balance"), c("17.1 average balance", Basis="average"), c("17.1 lowest balance", Basis="lowest"),
        c("17.1 average, calendar quarters", Basis="average", Calendar=True, Compounded="quarterly", Posted="quarterly"),
        c("17.1 lowest, bands in parts", Basis="lowest", Bands=BANDS, InParts=True),
        c("17.1 average, bands in parts", Basis="average", Bands=BANDS, InParts=True),
        c("17.1 over 360 days", YearDays=360), c("17.1 months of 30 days", YearDays=360, EvenMonths=True),
        c("17.1 lowest balance, months of 30 days", YearDays=360, EvenMonths=True, Basis="lowest", Calendar=True),
        c("17.1 real years", YearDays=0), c("17.1 smallest balance", Least="8000"),
        case("17.1 into a leap year", rule(YearDays=0, Posted="yearly", Compounded="yearly"), "2027-11-10", "2028-12-01", moves(("2027-11-10", "50000"))),
        c("17.2 one rate for all", Bands=BANDS), c("17.2 in parts", Bands=BANDS, InParts=True),
        c("17.2 in parts, each day", Bands=BANDS, InParts=True, Compounded="daily", Posted="quarterly"),
        c("17.3 each month of the calendar", Calendar=True), c("17.3 quarters, interest on interest", Posted="quarterly"),
        c("17.3 quarters, no interest on interest", Posted="quarterly", Compounded="quarterly"),
        c("17.3 a year, each day", Posted="yearly", Compounded="daily"), c("17.3 at the end", Posted="end", Compounded="end"),
        c("17.3 to another account", PaidOut=True),
        c("17.4 one tax", Taxes=["5"]), c("17.4 two taxes", Taxes=["5", "2.5"]), c("17.4 no tax", Taxes=[]),
        c("17.4 two taxes, to the even cent", Taxes=["5", "2.5"], Rounding={"Decimals": 2, "HalfEven": True}),
        case("rounding: no decimals", rule(Rounding={"Decimals": 0}), "2026-01-05", "2026-07-01", moves(("2026-01-05", "123456"), ("2026-03-09", "-23000"))), c("rounding: three decimals", Rounding={"Decimals": 3}),
        case("overdraft", rule(OverdraftRate="18"), "2026-01-05", "2026-05-20", moves(("2026-01-05", "2000"), ("2026-02-01", "-6000.10"), ("2026-03-20", "7000"))),
        case("overdraft, no interest on savings", rule("0", OverdraftRate="21.5", Calendar=True), "2026-01-31", "2026-04-10", moves(("2026-02-10", "-1234.56"),)),
        case("begun on the 31st", rule(), "2026-01-31", "2026-06-15", moves(("2026-01-31", "9999.99"))),
    ]
    dice = random.Random(17)
    for n in range(60):
        first = date(2026, 1, 1) + timedelta(dice.randrange(1500))
        until = first + timedelta(dice.randrange(20, 420))
        balance, list_, d = 0, [], first
        while d < until:
            change = dice.randrange(-balance, 3000000) if balance > 0 else dice.randrange(1, 3000000)
            balance += change
            list_.append((str(d), text(F(change, 100))))
            d += timedelta(dice.randrange(1, 60))
        r = rule(Bands=[{"From": "0", "Rate": str(F(dice.randrange(1, 40), 4).limit_denominator() * 1.0)}] if n % 3 else BANDS, InParts=dice.random() < .5,
                 Basis=dice.choice(["daily", "average", "lowest"]), Compounded=dice.choice(["daily", "monthly", "quarterly", "yearly", "end"]),
                 Posted=dice.choice(["monthly", "quarterly", "yearly", "end"]), Calendar=dice.random() < .5, YearDays=dice.choice([0, 360, 365]),
                 EvenMonths=dice.random() < .2, Taxes=dice.choice([[], ["5"], ["10", "1.5"]]), Rounding={"Decimals": 2, "HalfEven": dice.random() < .5})
        out.append(case(f"by chance {n + 1}", r, str(first), str(until), moves(*list_)))
    return out


def sums(postings, places=2):
    taxes = [F(t) for p in postings for t in p["Taxes"]]
    return sum(F(p["Interest"]) for p in postings), sum(taxes)


def deposits():
    """17.5 and 17.6"""
    out = []

    def add(name, amount, first, until, r, on, early):
        f, u, o = map(date.fromisoformat, (first, until, on))
        paid_in = moves((first, amount))
        full, _, _, _ = account(r, f, u, paid_in, close=True)
        interest, tax = sums(full)
        posted, balance, _, _ = account(r, f, o, paid_in)
        low = {**r, "Bands": [{"From": b["From"], "Rate": str(max(F(b["Rate"]) - F(early.get("Less", "0")), 0))} for b in early.get("Bands") or r["Bands"]]}
        low["Bands"] = [{"From": b["From"], "Rate": b["Rate"]} for b in low["Bands"]]
        if (o - f).days < early.get("LeastDays", 0):
            low["Bands"] = [{"From": "0", "Rate": "0"}]
        kept, _, _, _ = account(low, f, o, paid_in, close=True)
        (ki, kt), (pi, pt) = sums(kept), sums(posted)
        fee = F(early.get("Fee", "0")) + cents(F(amount) * F(early.get("FeePercent", "0")) / 100)
        fee_tax = sum(cents(fee * F(t) / 100) for t in early.get("FeeTaxes", []))
        out.append({"Name": name, "Deposit": {"Amount": amount, "From": first, "Until": until, "Rule": r}, "Interest": text(interest), "Tax": text(tax),
                    "AtTheEnd": text(F(amount) + interest - tax), "On": on, "Early": early, "Kept": text(ki), "Change": text(ki - pi), "ChangeTax": text(kt - pt),
                    "Fee": text(fee), "PaidOut": text(balance + (ki - pi) - (kt - pt) - fee - fee_tax)})

    end = dict(Posted="end", Compounded="end")
    add("12 months, 2 percent less", "50000", "2026-01-15", "2027-01-15", rule("9", **end), "2026-07-01", {"Less": "2"})
    add("posted each month, taken back", "50000", "2026-01-15", "2027-01-15", rule("9", Taxes=["5"]), "2026-07-01", {"Less": "2.5"})
    add("too short, a fee with tax", "8000.50", "2026-03-31", "2026-09-30", rule("7.25", Compounded="daily", Posted="end", Taxes=["5"]), "2026-04-20",
        {"LeastDays": 30, "Fee": "25", "FeePercent": "0.5", "FeeTaxes": ["15"]})
    add("rate of the time it was kept", "120000", "2026-02-28", "2028-02-28", rule("10.5", Posted="quarterly", Compounded="quarterly", Taxes=["5"]), "2027-03-05",
        {"Bands": [{"From": "0", "Rate": "8"}], "Less": "1"})
    add("rate cannot go below zero", "1000", "2026-01-01", "2026-12-31", rule("3", **end), "2026-06-30", {"Less": "5"})
    return out


def recurring():
    """17.7"""
    out = []

    def add(name, each, count, first, until, r, paid, on, m):
        f, u, o = map(date.fromisoformat, (first, until, on))
        # Without a clever method: how much was there on the last day for each part?
        late, fees = 0, F(0)
        for n in range(count):
            last = months_after(f, n) + timedelta(m.get("Days", 0))
            if last >= o:
                continue
            there = sum(F(p["Amount"]) for p in paid if date.fromisoformat(p["Date"]) <= last)
            missing = F(each) - min(max(there - n * F(each), 0), F(each))
            if missing > 0:
                late += 1
                fees += F(m.get("Fee", "0")) + cents(missing * F(m.get("FeePercent", "0")) / 100)
        end = months_after(u, late) if m.get("Longer") else u
        r2 = r
        if m.get("LessFrom") and late >= m["LessFrom"]:
            r2 = {**r, "Bands": [{"From": b["From"], "Rate": str(F(b["Rate"]) - F(m["Less"]))} for b in r["Bands"]]}
        postings, _, _, _ = account(r2, f, end, paid, close=True)
        interest, tax = sums(postings)
        out.append({"Name": name, "Plan": {"Each": each, "Count": count, "Every": 1, "Unit": "months", "First": first, "Until": until, "Rule": r}, "Paid": paid, "On": on, "Missed": m,
                    "Late": late, "Fees": text(fees), "End": str(end), "Interest": text(interest), "Tax": text(tax), "Balance": postings[-1]["Balance"]})

    r = rule("8", Taxes=["5"])
    on_time = moves(*[(str(months_after(date(2026, 1, 10), n)), "500") for n in range(6)])
    holes = moves(("2026-01-10", "500"), ("2026-02-25", "500"), ("2026-03-10", "300"), ("2026-04-10", "700"), ("2026-06-10", "500"))
    add("all on time", "500", 6, "2026-01-10", "2026-07-10", r, on_time, "2026-07-10", {"Days": 5, "Fee": "10", "Longer": True})
    add("a fee for each", "500", 6, "2026-01-10", "2026-07-10", r, holes, "2026-07-10", {"Days": 5, "Fee": "10", "FeePercent": "1"})
    add("longer", "500", 6, "2026-01-10", "2026-07-10", r, holes, "2026-07-10", {"Days": 5, "Longer": True})
    add("lower rate", "500", 6, "2026-01-10", "2026-07-10", r, holes, "2026-07-10", {"Days": 20, "Less": "3", "LessFrom": 2})
    add("no days to wait", "500", 6, "2026-01-10", "2026-07-10", r, holes, "2026-05-01", {"FeePercent": "2.5"})
    return out


def dividends():
    """17.10"""
    out = []

    def add(name, first, until, holders, each=None, pool=None, taxes=()):
        f, u = date.fromisoformat(first), date.fromisoformat(until)
        held = []
        for h in holders:
            n, d = 0, f
            while d < u:
                n += sum(int(m["Amount"]) for m in h if date.fromisoformat(m["Date"]) <= d)
                d += DAY
            held.append(n)
        if each:
            gross = [cents(F(each) * n / (u - f).days) for n in held]
        else:
            exact = [F(pool) * 100 * n / sum(held) for n in held]
            gross = [int(x) for x in exact]
            for i in sorted(range(len(held)), key=lambda i: (gross[i] - exact[i], i))[:int(F(pool) * 100) - sum(gross)]:
                gross[i] += 1
            gross = [F(g, 100) for g in gross]
        d = {"From": first, "Until": until, "Taxes": list(taxes), "Rounding": {"Decimals": 2}, "Each" if each else "Pool": each or pool}
        out.append({"Name": name, "Dividend": d, "Holders": holders, "ShareDays": held, "Gross": [text(g) for g in gross],
                    "Net": [text(g - sum(cents(g * F(t) / 100) for t in taxes)) for g in gross]})

    a = [moves(("2024-01-01", "100")), moves(("2026-03-01", "250"), ("2026-10-01", "-50")), moves(("2025-12-31", "7"), ("2026-06-30", "-7")), moves(("2027-02-01", "10"))]
    add("for one share", "2026-01-01", "2027-01-01", a, each="12.50", taxes=["10"])
    add("a pool", "2026-01-01", "2027-01-01", a, pool="1000.00", taxes=["10"])
    add("a pool of three equal parts", "2026-07-08", "2027-07-08", [moves(("2026-01-01", "1"))] * 3, pool="100.00")
    add("two taxes in a leap year", "2028-01-01", "2029-01-01", a, each="3.333", taxes=["10", "2.5"])
    return out


if __name__ == "__main__":
    print(json.dumps({"Statements": statements(), "Deposits": deposits(), "Recurring": recurring(), "Dividends": dividends()}, indent=None, separators=(",", ":")).replace('{"Name"', '\n{"Name"'))
