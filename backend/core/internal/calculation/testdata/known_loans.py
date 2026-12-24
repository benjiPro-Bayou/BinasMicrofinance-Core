#!/usr/bin/env python3
"""Works out known results for loans, apart from the program.

Exact fractions, one day after the other. An equal installment comes from the
formula of an annuity; the program finds it by trying. After a change:

    python3 testdata/known_loans.py > testdata/known_loans.json
"""
import json
import random
from datetime import date, timedelta
from fractions import Fraction as F

from known_savings import DAY, cents, months_after, moves, part_of_year, text

D = date.fromisoformat


def after(d, n, unit):
    return months_after(d, n) if unit == "months" else d + timedelta(n * (7 if unit == "weeks" else 1))


def tax(x, percents):
    return sum(cents(x * F(p) / 100) for p in percents)


class Plan:
    """The installments of one set of terms."""

    def __init__(self, loan, paid, principal, waiting=F(0)):
        self.loan, self.paid, self.waiting = loan, paid, waiting
        self.dates = [D(x["Due"]) for x in loan["Dates"]] if loan.get("Dates") else [after(paid, (n + 1) * loan["Every"], loan["Unit"]) for n in range(loan["Count"])]
        self.regular = loan.get("EvenMonths") and loan["Unit"] == "months" and not loan.get("Dates")
        self.next, self.last, self.left, self.ahead = 0, len(self.dates) - 1, principal, F(0)
        self.exact, self.used, self.x, self.new = F(0), F(0), None, True
        self.later, self.sooner = F(0), False

    def rate(self, d, known=None):
        r = F(self.loan["Rate"])
        for c in self.loan.get("Rates", []):
            if D(c["From"]) <= d and D(c["From"]) < (known or date.max):
                r = F(c["Rate"])
        return r

    def night(self, d, rate=None):
        """The part of a year between d and the next day. With even months the last night of a period takes the rest."""
        even = self.loan.get("EvenMonths") and self.loan["Unit"] == "months"
        p = part_of_year(d, {**self.loan, "EvenMonths": even})
        if self.regular and self.next <= self.last:
            whole = F(self.loan["Every"], 12)
            p = whole - self.used if d + DAY == self.dates[self.next] else min(p, whole - self.used)
        return p

    def period(self, n, known):
        """The interest of a coming period on 1.00, as far as rates are known."""
        if n < self.loan.get("InterestFree", 0):
            return F(0)
        keep = self.next, self.used
        self.next, self.used = n, F(0)
        d, s = self.dates[n - 1], F(0)
        while d < self.dates[n]:
            p = self.night(d)
            self.used += p
            s += p * self.rate(d, known) / 100
            d += DAY
        self.next, self.used = keep
        return s

    def weight(self, n):
        g = self.loan.get("GracePrincipal", 0)
        return (1 + F(self.loan.get("Step", "0")) / 100) ** ((n - g) // self.loan["StepEvery"]) if self.loan.get("StepEvery") else F(1)

    def annuity(self, on):
        """What a payment of 1.00 with each coming installment is worth on the day of the next one."""
        worth, factor, all_ = F(0), F(1), []
        for n in range(self.next, self.last + 1):
            if n > self.next:
                factor = F(round(factor / (1 + self.period(n, on)) * 10**60), 10**60)
            if n >= self.loan.get("GracePrincipal", 0):
                worth += factor * self.weight(n)
            elif n > self.next and not (self.loan.get("Compound") and n < self.loan.get("GraceInterest", 0)):
                factor = factor * (1 + self.period(n, on))  # interest is paid, principal waits
            all_.append(worth)
        return worth, factor, all_

    def installment(self):
        """The next installment: principal and interest. Call it on its day."""
        n, l, on = self.next, self.loan, self.dates[self.next]
        self.left += self.later
        self.later = F(0)
        owed = self.waiting + cents(self.exact)
        gross = self.left + self.ahead
        gp, gi, balloon = l.get("GracePrincipal", 0), l.get("GraceInterest", 0), F(l.get("Balloon", "0"))
        grows = n >= gp or l.get("Compound") and n < gi  # the interest of this period belongs to what must be paid back
        changed = any(D(c["From"]) < on and n > 0 and D(c["From"]) >= self.dates[n - 1] for c in l.get("Rates", []))
        if self.sooner and self.x is not None:
            if l.get("EqualPrincipal"):
                self.last = min(self.last, n + next(k for k in range(1000) if self.x * (k + 1) >= gross) if n >= gp else self.last)
            else:
                start = gross + (self.waiting + self.exact if grows else 0)
                enough = [k for k, w in enumerate(self.annuity(on)[2]) if w * self.x >= start - F(1, 10**20)]
                self.last = min(self.last, n + enough[0]) if enough else self.last
        self.sooner = False
        if self.x is None or self.new or changed and not l.get("EqualPrincipal"):
            if l.get("EqualPrincipal"):
                self.x = (gross - balloon) / (self.last - max(n, gp) + 1)
            else:
                worth, factor, _ = self.annuity(on)
                self.x = (gross + (self.waiting + self.exact if grows else 0) - balloon * factor) / worth
            self.new = False
        pay = cents(self.x * self.weight(n)) if n >= gp else F(0)
        if l.get("Multiple"):
            pay = cents(self.x * self.weight(n) / F(l["Multiple"]), 0) * F(l["Multiple"])
        if n == self.last:
            interest, principal = owed, gross
        elif n < gp:
            interest, principal = (F(0) if n < gi else owed), F(0)
        elif l.get("EqualPrincipal"):
            interest, principal = (F(0) if n < gi else owed), pay
        else:
            interest = min(owed, pay)
            principal = pay - interest
        principal = max(min(principal, gross), F(0))
        self.waiting = owed - interest
        gross -= principal
        used = min(self.ahead, principal)
        self.ahead -= used
        self.left = gross - self.ahead
        self.next, self.exact, self.used = n + 1, F(0), F(0)
        return principal - used, interest

    def over(self):
        return self.next > self.last or self.next > 0 and self.left == 0 and self.waiting == 0 and self.later == 0 and self.exact == 0

    def evening(self, d):
        """The interest of one night."""
        if self.next > self.last:
            return
        p = self.night(d)
        self.used += p
        if self.next >= self.loan.get("InterestFree", 0):
            self.exact += (self.left + (self.waiting if self.loan.get("Compound") else 0)) * self.rate(d) / 100 * p


def whole_plan(loan, terms, principal=None, paid=None, waiting=F(0), number=0):
    """All installments, when nothing unexpected happens."""
    paid = paid or D(loan["Paid"])
    principal = principal if principal is not None else F(loan["Principal"])
    if loan.get("Flat"):
        return flat(loan, terms, principal, paid, waiting, number)
    p = Plan(loan, paid, principal - sum(F(m["Amount"]) for m in loan.get("Later", [])), waiting)
    out, d = [], paid
    while not p.over():
        if d == p.dates[p.next]:
            before = p.left
            principal, interest = p.installment()
            if principal + interest:
                out.append(due(terms, number + p.next, d, principal, interest, before))
        for m in loan.get("Later", []):
            if D(m["Date"]) == d:
                p.left += F(m["Amount"])
                p.new = True
        p.evening(d)
        d += DAY
    return out


def flat(loan, terms, principal, paid, waiting, number):
    dates = [after(paid, (n + 1) * loan["Every"], loan["Unit"]) for n in range(loan["Count"])]
    years, d = F(0), paid
    if loan.get("EvenMonths"):
        years = F(loan["Every"] * (loan["Count"] - loan.get("InterestFree", 0)), 12)
    else:
        d = dates[loan["InterestFree"] - 1] if loan.get("InterestFree") else paid
        while d < dates[-1]:
            years += part_of_year(d, loan)
            d += DAY
    interest = cents(principal * F(loan["Rate"]) / 100 * years)
    gp, gi, n_ = loan.get("GracePrincipal", 0), loan.get("GraceInterest", 0), loan["Count"]
    part = cents(interest / (n_ - gi))
    each = cents(principal / (n_ - gp)) if loan.get("EqualPrincipal") or gp or gi else cents((principal + interest) / n_) - part
    out, left, rest = [], principal, interest
    for n, d in enumerate(dates):
        i, p = (part if n >= gi else F(0)), (each if n >= gp else F(0))
        if n == n_ - 1:
            i, p = rest, left
        if p + i:
            out.append(due(terms, number + n + 1, d, p, i + (waiting if n == gi else 0), left))
        left, rest = left - p, rest - i
    return out


KINDS = ["penalty", "tax", "fee", "interest", "principal"]


def due(terms, number, on, principal, interest, left):
    fees = [cents({"flat": F(f.get("Amount", "0")) * 100, "amount": F(terms["Loan"]["Principal"]), "interest": interest, "installment": principal + interest, "left": left}[f["Of"]]
                  * (F(f["Percent"]) if f["Of"] != "flat" else 1) / 100) for f in terms.get("Fees", []) if f["When"] == "installment"]
    fee_tax = sum(tax(x, f.get("Taxes", [])) for x, f in zip(fees, [f for f in terms.get("Fees", []) if f["When"] == "installment"]))
    return {"number": number, "on": on, "planned": interest, "fee_tax": fee_tax, "late": F(0), "numbers": F(0), "nights": 0,
            "is": {"penalty": F(0), "fee": sum(fees), "tax": tax(interest, terms.get("InterestTaxes", [])) + fee_tax, "interest": interest, "principal": principal},
            "paid": dict.fromkeys(KINDS, F(0)), "gone": dict.fromkeys(KINDS, F(0)), "done": None}


def open_(d, k=None):
    return d["is"][k] - d["paid"][k] - d["gone"][k] if k else sum(open_(d, k) for k in KINDS)


def base(d):
    return open_(d, "principal") + open_(d, "interest") + open_(d, "fee")


class Loan:
    """The life of a loan, one day after the other."""

    def __init__(self, c, events, on):
        self.c, t, self.held, self.dues, self.back = c, c["Terms"], F(0), [], F(0)
        l = t["Loan"]
        self.never = c["Recount"] == "never"
        self.interest_taxes = t.get("InterestTaxes", [])
        self.day, self.penalties, self.ended = D(l["Paid"]), F(0), None
        self.loan, self.number, self.carried, self.began = l, 0, F(0), D(l["Paid"])
        self.future = whole_plan(l, t) if self.never else []
        self.plan = None if self.never else self.agreed(l)
        self.excused = [(D(e["Date"]), D(e["Until"])) for e in events if e["Kind"] == "excuse" and D(e["Date"]) <= on]
        while True:
            self.morning()
            for e in events:
                if D(e["Date"]) == self.day:
                    self.event(e)
            if self.day == on:
                return
            self.evening()
            self.day += DAY

    def agreed(self, l):
        """The first installment is agreed on the day of the payout, whatever is paid before it."""
        make = lambda: Plan(l, self.day, F(l["Principal"]))
        return self.first(make(), make)

    def first(self, p, make):
        d = self.day
        while d < p.dates[0]:
            p.evening(d)
            d += DAY
        p.installment()
        out = make()
        out.x, out.new = p.x, False
        return out

    def morning(self):
        while self.never and self.future and self.future[0]["on"] == self.day:
            self.dues.append(self.future.pop(0))
            self.settle_done()
            self.use_held()
        if self.plan and not self.ended and not self.plan.over() and self.plan.dates[self.plan.next] == self.day:
            before = self.plan.left + self.plan.later
            p, i = self.plan.installment()
            if p + i:
                d = due(self.c["Terms"], self.number + self.plan.next, self.day, p, i, self.plan.left + p)
                self.dues.append(d)
                money = self.plan.ahead
                rest = self.pay(money, [d])
                self.plan.ahead = rest
                self.plan.left += money - rest
            self.use_held()

    def use_held(self):
        self.held = self.pay(self.held, self.dues)

    def settle_done(self):
        for d in self.dues:
            if d["done"] is None and open_(d) == 0:
                d["done"] = self.day

    def pay(self, money, dues):
        order = [s if isinstance(s, dict) else {"Kind": s} for s in self.c["Order"]]
        at = [s["Kind"] in ("fee", "interest") for s in order].index(True)
        order = order[:at] + [{"Kind": "tax"}] + order[at:]
        pairs = [(d, s) for d in dues for s in order] if self.c.get("OldestFirst") else [(d, s) for s in order for d in dues]
        for d, s in pairs:
            if s.get("When") == "past" and d["on"] >= self.day or s.get("When") == "due" and d["on"] < self.day:
                continue
            x = min(money, open_(d, s["Kind"]))
            d["paid"][s["Kind"]] += x
            money -= x
        self.settle_done()
        for d in dues:
            if d["done"] is None and open_(d) == 0:
                d["done"] = self.day
        return money

    def not_due(self):
        if self.ended:
            return F(0)
        return sum(open_(d, "principal") for d in self.future) if self.never else self.plan.left + self.plan.later

    def event(self, e):
        if e["Kind"] == "pay":
            money = self.pay(F(e["Amount"]), self.dues)
            how = e.get("Extra") or self.c["Extra"]
            if not money or self.ended or not (self.future if self.never else not self.plan.over()):
                self.back += money
            elif how == "refund":
                self.back += money
            elif how == "hold":
                self.held += money
            elif self.never:
                if how == "all":
                    weights = [open_(d) for d in self.future]
                    x = min(money, sum(weights))
                    exact = [x * 100 * w / sum(weights) for w in weights] if x else []
                    parts = [int(v) for v in exact]
                    for i in sorted(range(len(parts)), key=lambda i: (parts[i] - exact[i], i))[:int(x * 100) - sum(parts)]:
                        parts[i] += 1
                    for d, p in zip(self.future, parts):
                        self.pay(F(p, 100), [d])
                    self.back += money - x
                else:
                    for d in self.future if how == "next" else self.future[::-1]:
                        money = self.pay(money, [d])
                    self.back += money
                if self.future and all(open_(d) == 0 for d in self.future):
                    self.dues += self.future
                    self.future, self.ended = [], self.day
            else:
                x = min(money, self.not_due())
                self.back += money - x
                if self.c["Recount"] == "installment":
                    self.plan.later -= x
                else:
                    self.plan.left -= x
                if how == "next":
                    self.plan.ahead += x
                elif x and how == "last":
                    self.plan.sooner = True
                elif x:
                    self.plan.new = True

        if e["Kind"] == "change":
            new, waiting, principal = e["New"], self.accrued(), self.not_due() + F(e["New"].get("TopUp", "0"))
            loan = {**new["Loan"], "Decimals": 2, "Paid": str(self.day)}
            ahead = sum(d["paid"][k] for d in self.future for k in KINDS if k != "principal")
            principal -= ahead
            if new.get("Everything"):
                if waiting:
                    d = due(self.c["Terms"], 0, self.day, F(0), waiting, F(0))
                    d["is"] = {**dict.fromkeys(KINDS, F(0)), "interest": waiting, "tax": tax(waiting, self.interest_taxes)}
                    self.dues.append(d)
                    waiting = F(0)
                for d in self.dues:
                    principal += open_(d)
                    d["gone"] = {k: d["is"][k] - d["paid"][k] for k in KINDS}
                self.settle_done()
            self.number, self.loan, self.carried, self.began = max([d["number"] for d in self.dues] + [self.number]), loan, waiting, self.day
            if self.never:
                self.future = whole_plan(loan, self.c["Terms"], principal, self.day, waiting, self.number)
            else:
                self.plan = Plan(loan, self.day, principal, waiting)
                self.plan = self.first(self.plan, lambda: Plan(loan, self.day, principal, waiting))

    def evening(self):
        d_, l = self.day, self.loan
        excused = any(a <= d_ < b for a, b in self.excused)
        pen = self.c.get("Penalty", {})
        cap = [x for x in [F(pen.get("Most", "0")), cents(F(self.c["Terms"]["Loan"]["Principal"]) * F(pen.get("MostPercent", "0")) / 100)] if x]
        for d in self.dues:
            if base(d) <= 0:
                continue
            if self.plan:
                even = l.get("EvenMonths") and l["Unit"] == "months"
                d["late"] += open_(d, "principal") * self.plan.rate(d_) / 100 * part_of_year(d_, {**l, "EvenMonths": even})
            if not excused:
                agreed = max(d["planned"] - d["paid"]["interest"], 0)  # without the interest on late principal
                on = {"principal": open_(d, "principal"), "principal_interest": open_(d, "principal") + agreed, "all": open_(d, "principal") + agreed + open_(d, "fee"), None: F(0)}[pen.get("On")]
                d["nights"] += 1
                if d["nights"] > pen.get("After", 0) or pen.get("FromDue"):
                    d["numbers"] += on * F(pen.get("Rate", "0")) / 100 / pen.get("YearDays", 365)
            if self.plan:
                d["is"]["interest"] = d["planned"] + cents(d["late"])
            if d["nights"] > pen.get("After", 0) and not excused:
                more = cents(d["numbers"]) + F(pen.get("Amount", "0")) - d["is"]["penalty"]
                if cap:
                    more = min(more, min(cap) - self.penalties)
                more = max(more, F(0))
                d["is"]["penalty"] += more
                self.penalties += more
            d["is"]["tax"] = tax(d["is"]["interest"], self.interest_taxes) + d["fee_tax"] + tax(d["is"]["penalty"], pen.get("Taxes", []))
        if self.plan and not self.ended and not self.plan.over():
            self.plan.evening(d_)

    def rest(self):
        """What is still to come."""
        if self.never:
            return self.future
        import copy
        p, d, out = copy.deepcopy(self.plan), self.day, []
        while not self.ended and not p.over():
            if d > self.day and d == p.dates[p.next]:
                a, i = p.installment()
                if a + i:
                    out.append(due(self.c["Terms"], self.number + p.next, d, a, i, p.left + a))
            p.evening(d)
            d += DAY
        return out

    def accrued(self):
        if self.never:
            paid = [d["on"] for d in self.dues if d["planned"] and d["on"] > self.began]
            carried = F(0) if paid else self.carried
            start = (paid or [self.began])[-1]
            next_ = [d for d in self.future if d["planned"]]
            return carried + cents((next_[0]["planned"] - carried) * (self.day - start).days / (next_[0]["on"] - start).days) if next_ else F(0)
        return self.plan.waiting + cents(self.plan.exact) if self.plan.next <= self.plan.last else F(0)

    def answer(self):
        amounts = lambda d: [text(d["is"][k]) for k in ("penalty", "fee", "tax", "interest", "principal")]
        late = [d for d in self.dues if base(d) > 0 and d["on"] < self.day]
        rest = self.rest()
        # What it costs to end the loan now.
        early, principal, interest = self.c.get("Early", {}), self.not_due(), self.accrued()
        fee = F(early.get("Amount", "0")) + cents(principal * F(early.get("Percent", "0")) / 100) if principal else F(0)
        if early.get("AllInterest"):
            interest = sum(d["is"]["interest"] for d in rest)
        ahead = sum(d["paid"][k] for d in self.future for k in KINDS if k != "principal")
        end = sum(open_(d) for d in self.dues) + principal + interest + tax(interest, self.interest_taxes) + fee + tax(fee, early.get("Taxes", []))
        end = "" if self.ended or not rest and not sum(open_(d) for d in self.dues) else text(max(end - ahead - self.held, F(0)))
        return {"Dues": [{"Number": d["number"], "On": str(d["on"]), "Amounts": amounts(d), "Open": text(open_(d))} for d in self.dues],
                "Future": [{"On": str(d["on"]), "Open": text(open_(d))} for d in rest],
                "Left": text(self.not_due() + sum(open_(d, "principal") for d in self.dues)), "Accrued": text(self.accrued()), "Held": text(self.held), "Back": text(self.back), "End": end,
                "Late": late[0]["nights"] if late else 0}


BASE = {"Principal": "40000", "Rate": "18", "Count": 12, "Every": 1, "Unit": "months", "Paid": "2026-01-31", "EvenMonths": True, "YearDays": 360, "Decimals": 2}


def schedules():
    def add(name, terms=None, **more):
        loan = {**BASE, **more}
        t = {"Loan": loan, **(terms or {})}
        plan = whole_plan(loan, t)
        out.append({"Name": name, "Terms": t, "Plan": [[str(d["on"]), text(d["is"]["principal"]), text(d["is"]["interest"]), text(d["is"]["fee"]), text(d["is"]["tax"])] for d in plan]})
    out = []
    real = dict(EvenMonths=False, YearDays=365)
    add("14.1 declining balance")
    add("14.1 flat", Flat=True)
    add("14.1 flat, weeks, real days", Flat=True, EvenMonths=False, YearDays=365, Unit="weeks", Count=26)
    add("14.1 only interest", GracePrincipal=11)
    add("14.1 no interest", Rate="0")
    add("14.1 compound, interest waits six months", GracePrincipal=6, GraceInterest=6, Compound=True)
    add("14.1 simple, interest waits three months", GracePrincipal=3, GraceInterest=3, EqualPrincipal=True)
    add("14.2 equal principal", EqualPrincipal=True)
    add("14.2 grows by 5 percent every 3", Step="5", StepEvery=3)
    add("14.2 falls by 10 percent every 6", Step="-10", StepEvery=6, Count=24)
    add("14.2 balloon", Balloon="15000")
    add("14.2 balloon, equal principal", Balloon="10000", EqualPrincipal=True)
    add("14.4 the rate rises twice", Rates=[{"From": "2026-05-15", "Rate": "21"}, {"From": "2026-10-31", "Rate": "19.5"}], **real)
    add("14.4 a lower first period", Rate="9", Rates=[{"From": "2026-04-30", "Rate": "18"}])
    add("14.4 the rate falls, equal principal", EqualPrincipal=True, Rates=[{"From": "2026-06-10", "Rate": "12"}], **real)
    for n, more in {"actual/365": real, "actual/360": dict(EvenMonths=False, YearDays=360), "actual/actual": dict(EvenMonths=False, YearDays=0, Paid="2027-08-31", Count=18), "30/360": {}}.items():
        add("14.5 " + n, **more)
    for n, unit, every, count in (("every day", "days", 1, 90), ("every week", "weeks", 1, 52), ("two weeks", "weeks", 2, 26), ("a quarter", "months", 3, 8), ("a year", "months", 12, 3)):
        add("14.6 " + n, Unit=unit, Every=every, Count=count, **real)
    harvest = [{"Nominal": x, "Due": x} for x in ("2026-06-15", "2026-12-20", "2027-06-15", "2027-12-20")]
    add("14.6 harvest", Dates=harvest, **real)
    add("14.6 harvest, equal principal", Dates=harvest, EqualPrincipal=True, EvenMonths=False, YearDays=0)
    add("14.6 harvest, one after the other", Dates=harvest[:2], EvenMonths=False, YearDays=360)
    add("14.8 principal waits", GracePrincipal=4)
    add("14.8 no interest at first", InterestFree=2)
    add("14.8 no interest at first, equal principal", InterestFree=3, EqualPrincipal=True, **real)
    add("14.8 flat, both wait", Flat=True, GracePrincipal=2, GraceInterest=2)
    parts = [{"Date": "2026-03-10", "Amount": "15000"}, {"Date": "2026-06-30", "Amount": "5000"}]
    add("14.9 three parts", Later=parts, **real)
    add("14.9 three parts, equal principal", Later=parts, EqualPrincipal=True, **real)
    add("14.9 the second part on a due date", Later=[{"Date": "2026-04-30", "Amount": "10000.50"}])
    insurance = {"Name": "Insurance", "When": "installment", "Of": "left", "Percent": "0.05"}
    service = {"Name": "Service", "When": "installment", "Of": "flat", "Amount": "12.50", "Taxes": ["15"]}
    add("14.12 tax on interest", {"InterestTaxes": ["5"]})
    add("14.12 insurance and a taxed fee", {"Fees": [insurance, service]})
    add("14.12 a percentage of each installment", {"Fees": [{"Name": "F", "When": "installment", "Of": "installment", "Percent": "1", "Taxes": ["15", "2"]}], "InterestTaxes": ["5", "1"]})
    add("14.25 multiples of ten", Multiple="10")
    add("14.25 multiples of five, equal principal", Multiple="5", EqualPrincipal=True, Principal="40001.37")
    add("14.25 one cent for each", Principal="0.12", Rate="0")
    dice = random.Random(14)
    for n in range(60):
        more = dict(Principal=text(F(dice.randrange(100000, 90000000), 100)), Rate=str(dice.randrange(1, 140) / 4), Unit=dice.choice(["months", "months", "weeks", "days"]), Every=dice.choice([1, 1, 2, 3]),
                    Count=dice.randrange(2, 40), Paid=str(date(2026, 1, 1) + timedelta(dice.randrange(1400))), YearDays=dice.choice([0, 360, 365]), EvenMonths=dice.random() < .4,
                    EqualPrincipal=dice.random() < .4)
        if dice.random() < .3:
            more["GracePrincipal"] = dice.randrange(more["Count"])
        if dice.random() < .3 and not more["EqualPrincipal"]:
            more.update(Step=str(dice.randrange(-10, 15)), StepEvery=dice.randrange(1, 7))
        if dice.random() < .4:
            first = D(more["Paid"])
            more["Rates"] = [{"From": str(first + timedelta(x)), "Rate": str(dice.randrange(1, 140) / 4)} for x in sorted(dice.sample(range(1, 500), 2))]
        add(f"by chance {n + 1}", **more)
    return out


ORDER = ["penalty", "fee", "interest", "principal"]


def slots(order):
    return [s if isinstance(s, dict) else {"Kind": s} for s in order]


def lives():
    out = []

    def add(name, events, on, loan=None, terms=None, **more):
        c = {"Terms": {"Loan": {**BASE, "Paid": "2026-01-15", **(loan or {})}, **(terms or {})}, "Order": ORDER, "Extra": "next", "Recount": "daily", **more}
        c["Order"] = slots(c["Order"])
        x = Loan(c, events, D(on)).answer()
        out.append({"Name": name, "Contract": c, "Events": events, "On": on, **x})

    pay = lambda d, a, **m: {"Date": d, "Kind": "pay", "Amount": a, **m}
    real = dict(EvenMonths=False, YearDays=365)
    late = [pay("2026-02-15", "3667.20"), pay("2026-04-02", "2000"), pay("2026-05-20", "6000.55")]
    penalty = {"Rate": "24", "On": "principal_interest", "After": 5, "YearDays": 365}
    for mode in ("never", "daily", "installment"):
        add(f"14.13 in one order over all, {mode}", late, "2026-06-20", real, Recount=mode, Penalty=penalty)
        add(f"14.13 oldest first, {mode}", late, "2026-06-20", real, Recount=mode, Penalty=penalty, OldestFirst=True)
        add(f"14.13 late amounts first, {mode}", late, "2026-05-15", real, Recount=mode, Penalty=penalty,
            Order=[{"Kind": k, "When": w} for w in ("past", "due") for k in ("interest", "principal", "fee", "penalty")])
        for extra in ("next", "last", "all", "hold", "refund"):
            add(f"14.15 extra money: {extra}, {mode}", [pay("2026-02-15", "3667.20"), pay("2026-03-01", "9000"), pay("2026-04-15", "3667.20")], "2026-05-01", real, Recount=mode, Extra=extra)
            add(f"14.15 extra money, equal principal: {extra}, {mode}", [pay("2026-02-20", "8000"), pay("2026-05-02", "15000")], "2026-07-16", {**real, "EqualPrincipal": True}, Recount=mode, Extra=extra)
        add(f"14.17 a few days early, {mode}", [pay("2026-02-12", "3667.20"), pay("2026-03-10", "3667.20")], "2026-03-16", Recount=mode)
    add("14.16 a percentage of late principal", late, "2026-07-01", Penalty={"Rate": "36", "On": "principal", "YearDays": 360})
    add("14.16 days count from the due date", late, "2026-07-01", Penalty={**penalty, "FromDue": True, "After": 20})
    add("14.16 an amount once, with tax", late, "2026-07-01", Penalty={"Amount": "50", "After": 3, "Taxes": ["15"]})
    add("14.16 highest total", late, "2026-11-01", Penalty={**penalty, "MostPercent": "1"})
    add("14.16 highest total as an amount", late, "2026-11-01", Penalty={**penalty, "Amount": "20", "Most": "150.00", "MostPercent": "1"})
    add("14.16 not for our own delay", late + [{"Date": "2026-04-15", "Kind": "excuse", "Until": "2026-05-06"}], "2026-06-20", Penalty=penalty)
    add("14.17 weeks, never paid", [], "2026-06-01", dict(Unit="weeks", Count=10, **real), Penalty=penalty)
    add("14.12 taxes and fees of late money", late, "2026-06-20", real, {"InterestTaxes": ["5"], "Fees": [{"Name": "S", "When": "installment", "Of": "flat", "Amount": "12.50", "Taxes": ["15"]}]},
        Penalty={**penalty, "On": "all", "Taxes": ["15"]})
    add("14.1 flat, one part late", late, "2026-06-20", {"Flat": True}, Recount="never", Penalty=penalty)
    for mode in ("never", "daily"):
        add(f"14.14 early end with a fee, {mode}", late[:1], "2026-04-02", real, Recount=mode, Early={"Amount": "25", "Percent": "1.5", "Taxes": ["15"]}, Penalty=penalty)
        add(f"14.14 early end with all interest, {mode}", late, "2026-05-25", real, Recount=mode, Early={"AllInterest": True}, Extra="last")
        change = lambda on, loan, **m: {"Date": on, "Kind": "change", "New": {"Loan": {**BASE, **real, **loan}, **m}}
        add(f"14.19 more time and a lower rate, {mode}", late + [change("2026-05-28", {"Count": 18, "Rate": "15"})], "2026-08-30", real, Recount=mode, Penalty=penalty)
        add(f"14.19 late money into the new plan, {mode}", late + [change("2026-06-03", {"Count": 24}, Everything=True)], "2026-08-01", real, {"InterestTaxes": ["5"]}, Recount=mode, Penalty=penalty)
        add(f"14.19 three months without payments, {mode}", late[:1] + [change("2026-02-20", {"Count": 14, "GracePrincipal": 3, "GraceInterest": 3, "EqualPrincipal": True})], "2026-04-29", real, Recount=mode)
        add(f"14.19 more money, {mode}", [late[0], change("2026-03-01", {"Count": 12}, TopUp="20000")], "2026-05-02", real, Recount=mode, Penalty=penalty)
    dice = random.Random(16)
    for n in range(80):
        first = date(2026, 1, 1) + timedelta(dice.randrange(1400))
        unit, count = dice.choice([("months", dice.randrange(4, 15)), ("weeks", dice.randrange(6, 30))])
        loan = dict(Principal=text(F(dice.randrange(100000, 9000000), 100)), Rate=str(dice.randrange(4, 140) / 4), Unit=unit, Count=count, Paid=str(first), YearDays=dice.choice([0, 360, 365]),
                    EvenMonths=dice.random() < .4, EqualPrincipal=dice.random() < .4)
        events, d = [], first
        for _ in range(dice.randrange(1, 9)):
            d += timedelta(dice.randrange(1, 45))
            events.append(pay(str(d), text(F(loan["Principal"]) / count * dice.choice([F(1, 2), 1, F(6, 5), 2, 3]) // F(1, 100) / 100), **({"Extra": dice.choice(["next", "last", "all", "hold", "refund"])} if dice.random() < .5 else {})))
        order = ORDER[:]
        dice.shuffle(order)
        on = str(d + timedelta(dice.randrange(0, 60)))
        add(f"by chance {n + 1}", events, on, loan, {"InterestTaxes": dice.choice([[], ["5"]])}, Order=order, OldestFirst=dice.random() < .5, Recount=dice.choice(["never", "daily", "installment"]),
            Extra=dice.choice(["next", "last", "all", "hold"]), Penalty=dice.choice([{}, penalty, {**penalty, "MostPercent": "2", "On": "principal"}, {**penalty, "FromDue": True, "On": "all", "Amount": "10"}]))
    return out


def costs():
    """The yearly rate of the true cost, found by halving."""
    from decimal import Decimal, getcontext
    getcontext().prec = 50
    out = []

    def add(name, unit, every, flows):
        first = D(flows[0][0])
        times = []
        for d, a in flows:
            d, m = D(d), 0
            while unit == "months" and months_after(first, m + 1) <= d:
                m += 1
            times.append((Decimal(m) / 12 + Decimal((d - months_after(first, m)).days) / 365, Decimal(a)))
        low, high = Decimal(0), Decimal(200)
        for _ in range(130):
            middle = (low + high) / 2
            if sum(a / (1 + middle) ** t for t, a in times) > 0:
                high = middle
            else:
                low = middle
        effective = (low + high) / 2
        period = Decimal(every) / 12 if unit == "months" else Decimal(every * (7 if unit == "weeks" else 1)) / 365
        rate = ((1 + effective) ** period - 1) / period
        out.append({"Name": name, "Unit": unit, "Every": every, "Flows": moves(*flows), "Rate": str(round(rate * 100, 6)), "Effective": str(round(effective * 100, 6))})

    monthly = lambda first, n, a: [(str(months_after(D(first), k)), a) for k in range(1, n + 1)]
    add("12 months and a fee", "months", 1, [("2026-01-31", "39000")] + monthly("2026-01-31", 12, "-3667.20"))
    add("weeks", "weeks", 1, [("2026-01-05", "1000")] + [(str(D("2026-01-05") + timedelta(7 * k)), "-55") for k in range(1, 21)])
    add("two weeks, dear", "weeks", 2, [("2026-01-05", "1000")] + [(str(D("2026-01-05") + timedelta(14 * k)), "-400") for k in range(1, 5)])
    add("in two parts, one payment", "months", 1, [("2026-01-15", "10000"), ("2026-04-20", "5000"), ("2027-03-01", "-17250.75")])
    add("daily", "days", 1, [("2026-01-01", "500")] + [(str(D("2026-01-01") + timedelta(k)), "-10.50") for k in range(1, 51)])
    add("half a cent of cost", "months", 1, [("2026-01-01", "100000"), ("2027-01-01", "-100001")])
    return out


print(json.dumps({"Costs": costs(), "Schedules": schedules(), "Lives": lives()}, separators=(",", ":")).replace('{"Name"', '\n{"Name"'))
