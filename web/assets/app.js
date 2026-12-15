/* UPI / QR Ph Collection Board — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out for itself, so there is no second copy
 * of the settlement states, the cash-against-digital split or the payload
 * layouts to drift out of step with the ones that are tested.
 *
 * In particular: the sentence that goes with a settlement state, and the line
 * that says which register rows a figure was replayed from, are both produced
 * by the server and printed here verbatim. The interface is not allowed to
 * paraphrase either of them into something shorter and more comforting.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a customer name or a payment reference is whatever somebody typed, and it goes
 * into the page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  /* a derivation line: which register rows a figure was replayed from */
  function derived(derivation) {
    if (!derivation) return el("p", "derived", "");
    return el("p", "derived", derivation.says);
  }

  /* a width class in five-per-cent steps, so no inline style is needed */
  function widthClass(percent) {
    var step = Math.round(Math.max(0, Math.min(100, percent)) / 5) * 5;
    return "w" + step;
  }

  /* ---------- state the page keeps ---------- */

  var state = null;         // the last /api/state payload
  var dues = null;          // the last /api/dues payload
  var ledger = null;        // the last /api/ledger payload
  var qrphObjects = [];     // the QR Ph account objects being edited

  function actor() {
    var select = byId("actor");
    return select && select.value ? select.value : "";
  }

  function isOwner() {
    if (!state) return false;
    for (var i = 0; i < state.actors.length; i++) {
      if (state.actors[i].name === actor()) return state.actors[i].role === "owner";
    }
    return false;
  }

  function asOf() { return byId("asof").value || ""; }

  function currencyHint() {
    if (!state) return "";
    var currency = state.firm.currency;
    var unit = currency === "PHP" ? "centavos" : "paise";
    return "in " + currency + ", stored as whole " + unit + "; two decimal places at most, never rounded";
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    flash("");
    if (name === "board") { runBoard(); runSpread(); }
    if (name === "dues") loadDues();
    if (name === "collect") loadDues().then(drawCollectState);
    if (name === "register") loadLedger();
    if (name === "settings") drawSettings();
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- the collection board ---------- */

  function crewRow(row, currency) {
    var card = el("div", "crew" + (row.cashShare >= 80 && row.total.minor > 0 ? " cashy" : ""));
    var head = el("h4");
    head.appendChild(el("span", "name2", row.actor));
    if (row.role) head.appendChild(el("span", "roleflag", row.role));
    head.appendChild(el("span", "total", money(row.total)));
    card.appendChild(head);

    var bar = el("div", "sharebar");
    var total = row.total.minor || 1;
    bar.appendChild(el("i", "cash " + widthClass(row.cash.minor * 100 / total)));
    bar.appendChild(el("i", "digital " + widthClass(row.digital.minor * 100 / total)));
    bar.appendChild(el("i", "other " + widthClass(row.other.minor * 100 / total)));
    card.appendChild(bar);

    var list = el("dl");
    [
      ["Cash", money(row.cash), row.cashCount + " collection(s) · " + row.cashShare + "% of the total", "cash"],
      ["Digital", money(row.digital), row.digitalCount + " collection(s)", ""],
      ["Other", money(row.other), row.otherCount + " collection(s)", ""],
      ["Reconciled", money(row.reconciled), "checked against a named source", ""],
      ["Unreconciled", money(row.unreconciled), "nobody has checked it", ""],
      ["Reversed", money(row.reversed), row.reversedCount + " row(s), not in the total", ""]
    ].forEach(function (cell) {
      var group = el("div");
      group.appendChild(el("dt", null, cell[0]));
      var value = el("dd", cell[3], cell[1]);
      value.appendChild(el("span", "n2", cell[2]));
      group.appendChild(value);
      list.appendChild(group);
    });
    card.appendChild(list);

    var rows = el("ul", "rows");
    (row.collections || []).forEach(function (view) { rows.appendChild(collectionItem(view)); });
    (row.reversals || []).forEach(function (view) { rows.appendChild(collectionItem(view)); });
    if (rows.childNodes.length) card.appendChild(rows);

    card.appendChild(derived(row.derivedFrom));
    return card;
  }

  function collectionItem(view) {
    var item = el("li", view.reversed ? "reversed" : null);
    item.appendChild(el("span", "r", "#" + view.row + " "));
    item.appendChild(document.createTextNode(view.says));
    if (view.reversed) {
      item.appendChild(el("span", "r", " Reversed at #" + view.reversedByRow + " by " + view.reversedBy + ": " + view.reversedReason));
    }
    if (view.reconciled) {
      item.appendChild(el("span", "r", " Reconciled at #" + view.reconciledByRow + " by " + view.reconciledBy +
        " against " + view.reconciledSource + (view.selfReconciled ? " — the same person who collected it" : "")));
    }
    return item;
  }

  function money(amount) {
    if (!amount) return "";
    // The server already grouped and signed it; the minor units travel beside it
    // so nothing here has to do arithmetic on a decimal string.
    var symbol = amount.currency === "PHP" ? "₱" : "₹";
    var minor = amount.minor;
    var negative = minor < 0;
    if (negative) minor = -minor;
    var whole = String(Math.floor(minor / 100));
    var fraction = String(minor % 100);
    while (fraction.length < 2) fraction = "0" + fraction;
    var grouped = amount.currency === "PHP" ? groupThousands(whole) : groupIndian(whole);
    return (negative ? "-" : "") + symbol + grouped + "." + fraction;
  }

  function groupThousands(whole) {
    var parts = [];
    while (whole.length > 3) { parts.unshift(whole.slice(-3)); whole = whole.slice(0, -3); }
    parts.unshift(whole);
    return parts.join(",");
  }

  function groupIndian(whole) {
    if (whole.length <= 3) return whole;
    var tail = whole.slice(-3);
    var head = whole.slice(0, -3);
    var parts = [];
    while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
    if (head) parts.unshift(head);
    return parts.join(",") + "," + tail;
  }

  function drawBoard(board) {
    var host = byId("board-body");
    clear(host);
    host.appendChild(el("p", "says", board.says));

    if (board.rows.length) {
      var counts = el("div", "counts");
      [
        ["Total marked paid", money(board.totals.total), ""],
        ["Cash", money(board.totals.cash), "amber"],
        ["Digital", money(board.totals.digital), "green"],
        ["Unreconciled", money(board.totals.unreconciled), "amber"],
        ["Reversed", money(board.totals.reversed), board.totals.reversed.minor ? "red" : "grey"]
      ].forEach(function (cell) {
        var box = el("div", "c " + cell[2]);
        box.appendChild(el("div", "n", cell[1]));
        box.appendChild(el("div", "l", cell[0]));
        counts.appendChild(box);
      });
      host.appendChild(counts);
      board.rows.forEach(function (row) { host.appendChild(crewRow(row, board.currency)); });
    }
    host.appendChild(derived(board.derivedFrom));
  }

  function runBoard() {
    var day = byId("board-day").value;
    byId("board-export").setAttribute("href", "api/collection-board.csv" + query({ on: day }));
    return api("GET", "api/board" + query({ on: day })).then(drawBoard).catch(fail);
  }

  function drawSpread(spread) {
    var host = byId("spread-body");
    clear(host);
    host.appendChild(el("p", "says", spread.says));
    spread.rows.forEach(function (row) { host.appendChild(crewRow(row, state ? state.firm.currency : "INR")); });
    host.appendChild(derived(spread.derivedFrom));
  }

  function runSpread() {
    var params = { from: byId("spread-from").value, to: byId("spread-to").value };
    byId("spread-export").setAttribute("href", "api/collection-spread.csv" + query(params));
    return api("GET", "api/spread" + query(params)).then(drawSpread).catch(fail);
  }

  /* ---------- pending dues ---------- */

  function dueCard(invoice) {
    var card = el("div", "due " + settlementColour(invoice.settlement));
    var head = el("h4");
    head.appendChild(el("span", "ref", invoice.invoice));
    head.appendChild(el("span", "chip " + settlementColour(invoice.settlement), settlementLabel(invoice.settlement)));
    head.appendChild(el("span", "amt", money(invoice.amount)));
    card.appendChild(head);

    var meta = el("p", "meta");
    meta.appendChild(document.createTextNode(invoice.customer + " · raised " + invoice.raisedOn + " by " + invoice.raisedBy));
    if (invoice.dueOn) meta.appendChild(document.createTextNode(" · due " + invoice.dueOn));
    if (invoice.overdue) meta.appendChild(el("span", "overdue", " · " + invoice.daysOverdue + " day(s) past due"));
    if (invoice.note) meta.appendChild(document.createTextNode(" · " + invoice.note));
    card.appendChild(meta);

    card.appendChild(el("p", "says", invoice.says));

    var rows = el("ul", "rows");
    (invoice.collections || []).forEach(function (view) { rows.appendChild(collectionItem(view)); });
    (invoice.reversals || []).forEach(function (view) { rows.appendChild(collectionItem(view)); });
    if (rows.childNodes.length) card.appendChild(rows);

    card.appendChild(derived(invoice.derivedFrom));
    return card;
  }

  /* These two read the labels and colours out of the server's own answer where
     it gave one, and fall back to the state code itself rather than inventing a
     friendlier word for it. */
  function settlementLabel(settlement) {
    var labels = {
      "not-recorded": "nothing recorded",
      "part-recorded": "part recorded",
      "marked-paid": "marked paid, unreconciled",
      "reconciled": "reconciled",
      "over-recorded": "over-recorded",
      "voided": "voided"
    };
    return labels[settlement] || settlement;
  }

  function settlementColour(settlement) {
    if (settlement === "reconciled") return "green";
    if (settlement === "marked-paid" || settlement === "part-recorded") return "amber";
    if (settlement === "over-recorded") return "red";
    return "grey";
  }

  function drawDues(payload) {
    var summaryHost = byId("dues-summary");
    clear(summaryHost);
    var summary = payload.summary;
    var counts = el("div", "counts");
    [
      ["Nothing recorded", summary.notRecorded, summary.notRecorded ? "amber" : "grey"],
      ["Part recorded", summary.partRecorded, summary.partRecorded ? "amber" : "grey"],
      ["Marked paid", summary.markedPaid, "grey"],
      ["Reconciled", summary.reconciled, "green"],
      ["Over-recorded", summary.overRecorded, summary.overRecorded ? "red" : "grey"],
      ["Unaccounted for", money(summary.outstanding), ""]
    ].forEach(function (cell) {
      var box = el("div", "c " + cell[2]);
      box.appendChild(el("div", "n", cell[1]));
      box.appendChild(el("div", "l", cell[0]));
      counts.appendChild(box);
    });
    summaryHost.appendChild(counts);
    summaryHost.appendChild(el("p", "says", summary.says));
    summaryHost.appendChild(derived(summary.derivedFrom));

    var host = byId("dues-body");
    clear(host);
    if (!payload.pending.length) {
      host.appendChild(el("p", "empty", "No invoice is unaccounted for as of " + payload.asOf +
        ". Read the sentence above before taking that as everybody having paid."));
    }
    payload.pending.forEach(function (invoice) { host.appendChild(dueCard(invoice)); });

    var all = byId("dues-all");
    clear(all);
    if (!payload.invoices.length) {
      all.appendChild(el("p", "empty", "There are no invoices on the register yet."));
    }
    payload.invoices.forEach(function (invoice) { all.appendChild(dueCard(invoice)); });
  }

  function loadDues() {
    byId("dues-export").setAttribute("href", "api/pending-dues.csv" + query({ asOf: asOf() }));
    return api("GET", "api/dues" + query({ asOf: asOf() })).then(function (payload) {
      dues = payload;
      drawDues(payload);
      fillInvoiceSelects();
      return payload;
    }).catch(fail);
  }

  /* ---------- show a code and mark it paid ---------- */

  function fillInvoiceSelects() {
    if (!dues) return;
    var collectible = dues.invoices.filter(function (invoice) {
      return invoice.settlement !== "voided" && invoice.outstanding.minor > 0;
    });
    fillSelect(byId("collect-invoice"), collectible.map(function (invoice) {
      return { value: invoice.invoice, label: invoice.invoice + " — " + invoice.customer + " — " + money(invoice.outstanding) + " outstanding" };
    }), "— no invoice has anything outstanding —");

    var voidable = dues.invoices.filter(function (invoice) { return invoice.settlement !== "voided"; });
    fillSelect(byId("void-invoice"), voidable.map(function (invoice) {
      return { value: invoice.invoice, label: invoice.invoice + " — " + invoice.customer };
    }), "— nothing to void —");
  }

  /* Every option gets an explicit value. An option with no value attribute
     submits its own label text, which has already turned a placeholder into a
     stored value in other tools in this catalogue. */
  function fillSelect(select, options, emptyLabel) {
    if (!select) return;
    var previous = select.value;
    clear(select);
    if (!options.length) {
      var blank = el("option", null, emptyLabel);
      blank.value = "";
      blank.disabled = true;
      select.appendChild(blank);
      select.value = "";
      return;
    }
    options.forEach(function (option) {
      var node = el("option", null, option.label);
      node.value = option.value;
      select.appendChild(node);
    });
    if (previous) select.value = previous;
    if (!select.value) select.value = options[0].value;
  }

  function currentInvoice() {
    var reference = byId("collect-invoice").value;
    if (!dues || !reference) return null;
    for (var i = 0; i < dues.invoices.length; i++) {
      if (dues.invoices[i].invoice === reference) return dues.invoices[i];
    }
    return null;
  }

  function drawCollectState() {
    var host = byId("collect-state");
    clear(host);
    var invoice = currentInvoice();
    if (!invoice) {
      host.appendChild(el("p", "empty", "Raise an invoice first; a collection is always against one."));
      return;
    }
    host.appendChild(dueCard(invoice));
    byId("collect-amount").value = (invoice.outstanding.minor / 100).toFixed(2);
    byId("collect-amount-hint").textContent = currencyHint();
  }

  function drawCode(code) {
    var host = byId("code-body");
    clear(host);

    var box = el("div", "codebox");
    var image = document.createElement("img");
    image.setAttribute("src", "api/qr.svg" + query({ invoice: code.invoice, rail: code.rail }));
    image.setAttribute("alt", "Payment code for invoice " + code.invoice);
    box.appendChild(image);

    var facts = el("div", "facts");
    var list = el("dl");
    [
      ["Paying", code.payee, "payee"],
      ["Amount", money(code.amount), ""],
      ["Invoice", code.invoice, ""],
      ["Symbol", "version " + code.version + ", mask " + code.mask, ""]
    ].forEach(function (cell) {
      var group = el("div");
      group.appendChild(el("dt", null, cell[0]));
      group.appendChild(el("dd", cell[2], cell[1]));
      list.appendChild(group);
    });
    facts.appendChild(list);

    var stamp = el("p");
    if (code.layoutProven && code.layoutProven.proven) {
      stamp.appendChild(el("span", "stamp ok", "layout tested once"));
    } else {
      stamp.appendChild(el("span", "stamp", "unverified layout"));
    }
    facts.appendChild(stamp);

    facts.appendChild(el("p", "derived", "The exact payload the code carries, so you can read it, check it, or send it to your bank if a code is refused:"));
    facts.appendChild(el("pre", "payload", code.payload));
    box.appendChild(facts);
    host.appendChild(box);

    (code.warnings || []).forEach(function (warning, index) {
      host.appendChild(el("p", "warnbox" + (index === 0 ? " hard" : (code.layoutProven && code.layoutProven.proven ? " soft" : " hard")), warning));
    });
  }

  function runCode() {
    var invoice = byId("collect-invoice").value;
    var rail = byId("collect-rail").value;
    if (!invoice) { flash("Pick an invoice first.", "bad"); return; }
    if (!rail) { flash("Pick a rail first.", "bad"); return; }
    api("GET", "api/code" + query({ invoice: invoice, rail: rail })).then(function (code) {
      drawCode(code);
      flash("");
    }).catch(function (err) {
      clear(byId("code-body"));
      byId("code-body").appendChild(el("p", "warnbox hard", err.message));
      fail(err);
    });
  }

  /* ---------- the register ---------- */

  function drawLedger(payload) {
    byId("register-says").textContent = payload.says;
    var body = byId("register-table").querySelector("tbody");
    clear(body);
    byId("register-empty").hidden = payload.entries.length > 0;

    var supersededRows = {};
    payload.entries.forEach(function (entry) {
      if ((entry.kind === "reversal" || entry.kind === "void") && entry.supersedes) supersededRows[entry.supersedes] = entry.seq;
    });

    payload.entries.slice().reverse().forEach(function (entry) {
      var tr = document.createElement("tr");
      if (supersededRows[entry.seq]) tr.className = "gone";
      tr.appendChild(el("td", "mono", "#" + entry.seq));

      var what = el("td", "what", kindLabel(entry.kind));
      if (supersededRows[entry.seq]) what.appendChild(el("span", "sub2", "superseded by #" + supersededRows[entry.seq]));
      if (entry.supersedes) what.appendChild(el("span", "sub2", "supersedes #" + entry.supersedes));
      if (entry.confirms) what.appendChild(el("span", "sub2", "confirms #" + entry.confirms));
      tr.appendChild(what);

      tr.appendChild(el("td", "mono", (entry.recordedAt || "").replace("T", " ").slice(0, 16)));
      tr.appendChild(el("td", null, entry.actor));

      var invoiceCell = el("td", "mono", entry.invoice || "");
      if (entry.customer) invoiceCell.appendChild(el("span", "sub2", entry.customer));
      tr.appendChild(invoiceCell);

      var amountCell = el("td", "num mono", entry.amount ? money(entry.amount) : "");
      if (entry.method) amountCell.appendChild(el("span", "sub2", entry.method));
      tr.appendChild(amountCell);

      tr.appendChild(el("td", "mono", entry.collectedOn || entry.raisedOn || ""));

      var evidence = el("td", null, entry.evidence || entry.source || "");
      if (entry.reason) evidence.appendChild(el("span", "sub2", entry.reason));
      if (entry.was || entry.now) evidence.appendChild(el("span", "sub2", (entry.was || "(nothing)") + " → " + entry.now));
      tr.appendChild(evidence);

      tr.appendChild(el("td", null, entry.note || ""));
      body.appendChild(tr);
    });

    var live = payload.entries.filter(function (entry) {
      return entry.kind === "collection" && !supersededRows[entry.seq];
    });
    fillSelect(byId("rev-row"), live.map(function (entry) {
      return { value: String(entry.seq), label: "#" + entry.seq + " — " + entry.invoice + " — " + money(entry.amount) + " — " + entry.actor };
    }), "— no live collection to reverse —");

    var reconciled = {};
    payload.entries.forEach(function (entry) {
      if (entry.kind === "reconciliation" && entry.confirms) reconciled[entry.confirms] = true;
    });
    fillSelect(byId("rec-row"), live.filter(function (entry) { return !reconciled[entry.seq]; }).map(function (entry) {
      return { value: String(entry.seq), label: "#" + entry.seq + " — " + entry.invoice + " — " + money(entry.amount) + " — " + entry.actor };
    }), "— nothing is waiting to be reconciled —");
  }

  function kindLabel(kind) {
    var labels = {
      "invoice": "Invoice raised",
      "void": "Invoice voided",
      "collection": "Marked paid",
      "reversal": "Collection reversed",
      "reconciliation": "Reconciled",
      "payee-change": "Payee changed"
    };
    return labels[kind] || kind;
  }

  function loadLedger() {
    return api("GET", "api/ledger").then(function (payload) {
      ledger = payload;
      drawLedger(payload);
      return payload;
    }).catch(fail);
  }

  /* ---------- settings ---------- */

  function drawSettings() {
    if (!state) return;
    byId("f-name").value = state.firm.name || "";
    byId("f-currency").value = state.firm.currency || "INR";
    byId("f-mcc").value = state.firm.categoryCode || "";
    byId("f-terminal").value = state.firm.terminal || "";
    byId("u-vpa").value = state.firm.upi.vpa || "";
    byId("u-name").value = state.firm.upi.name || "";
    byId("q-template").value = state.firm.qrph.accountTemplate || "";
    byId("q-merchant").value = state.firm.qrph.merchantName || "";
    byId("q-city").value = state.firm.qrph.merchantCity || "";
    qrphObjects = (state.firm.qrph.accountObjects || []).slice();
    drawQRPHObjects();
    drawRoster();
    drawProofState();
    byId("data-file-full").textContent = state.dataFile;
  }

  function drawQRPHObjects() {
    var host = byId("q-objects");
    clear(host);
    if (!qrphObjects.length) {
      host.appendChild(el("p", "empty", "No account objects yet. This tool ships none, because it has no published list to ship."));
      return;
    }
    qrphObjects.forEach(function (object, index) {
      var row = el("div", "listrow");
      row.appendChild(el("span", "name2", object.id));
      row.appendChild(el("span", null, object.value));
      var remove = el("button", null, "Remove");
      remove.setAttribute("type", "button");
      remove.addEventListener("click", function () {
        qrphObjects.splice(index, 1);
        drawQRPHObjects();
      });
      row.appendChild(remove);
      host.appendChild(row);
    });
  }

  function drawRoster() {
    var host = byId("roster");
    clear(host);
    if (!state.actors.length) {
      host.appendChild(el("p", "empty", "Nobody is on the roster yet. Add yourself as an owner to begin."));
      return;
    }
    state.actors.forEach(function (person) {
      var row = el("div", "listrow");
      row.appendChild(el("span", "name2", person.name));
      row.appendChild(el("span", "roleflag", person.role));
      if (!person.active) row.appendChild(el("span", "inactive", "no longer recording"));
      var toggle = el("button", null, person.active ? "Mark as left" : "Make active");
      toggle.setAttribute("type", "button");
      toggle.addEventListener("click", function () {
        api("PUT", "api/actor", { name: person.name, role: person.role, active: !person.active })
          .then(loadState).then(function () { flash("Roster updated.", "ok"); }).catch(fail);
      });
      row.appendChild(toggle);
      host.appendChild(row);
    });
  }

  function drawProofState() {
    var host = byId("proof-state");
    clear(host);
    [["UPI", state.firm.upiProven], ["QR Ph", state.firm.qrphProven]].forEach(function (pair) {
      var row = el("div", "listrow");
      row.appendChild(el("span", "name2", pair[0]));
      if (pair[1] && pair[1].proven) {
        row.appendChild(el("span", "stamp ok", "tested"));
        row.appendChild(el("span", null, "by " + pair[1].by + " on " + pair[1].on + " with " + pair[1].app));
      } else {
        row.appendChild(el("span", "stamp", "unverified layout"));
        row.appendChild(el("span", null, "no code on this rail has been shown to work"));
      }
      host.appendChild(row);
    });
  }

  /* ---------- wiring ---------- */

  function loadState() {
    return api("GET", "api/state").then(function (payload) {
      state = payload;
      byId("caveat").textContent = payload.caveat;
      byId("data-file").textContent = payload.dataFile.split("/").pop();
      byId("data-file").setAttribute("title", payload.dataFile);

      fillSelect(byId("actor"), payload.actors.filter(function (person) { return person.active; })
        .map(function (person) { return { value: person.name, label: person.name + " (" + person.role + ")" }; }),
        "— nobody is on the roster; add somebody under Settings —");

      fillSelect(byId("collect-method"), payload.methods.map(function (method) {
        return { value: method.code, label: method.label + (method.needsReference ? " — needs a reference" : "") };
      }), "—");

      fillSelect(byId("collect-rail"), payload.rails.map(function (rail) {
        return { value: rail, label: rail === "qrph" ? "QR Ph (Philippines)" : "UPI (India)" };
      }), "— no rail is available for this currency —");

      fillSelect(byId("board-jump"), payload.days.map(function (day) {
        return { value: day, label: day };
      }), "— nothing recorded on any day yet —");

      byId("inv-amount-hint").textContent = currencyHint();
      byId("collect-amount-hint").textContent = currencyHint();
      return payload;
    });
  }

  function post(path, body, message) {
    return api("POST", path, body).then(function (result) {
      var text = message;
      if (result && result.invoice) text += " " + result.invoice.says;
      flash(text, result && result.invoice && result.invoice.settlement === "over-recorded" ? "bad" : "ok");
      return loadState().then(loadDues).then(loadLedger);
    }).catch(fail);
  }

  byId("actor").addEventListener("change", function () { drawSettings(); });
  byId("asof").addEventListener("change", function () { loadDues(); });
  byId("board-run").addEventListener("click", runBoard);
  byId("board-print").addEventListener("click", function () { window.print(); });
  byId("dues-print").addEventListener("click", function () { window.print(); });
  byId("spread-run").addEventListener("click", runSpread);
  byId("board-jump").addEventListener("change", function () {
    if (byId("board-jump").value) { byId("board-day").value = byId("board-jump").value; runBoard(); }
  });
  byId("collect-invoice").addEventListener("change", function () {
    drawCollectState();
    clear(byId("code-body"));
  });
  byId("collect-method").addEventListener("change", function () {
    var method = byId("collect-method").value;
    var needs = false;
    (state ? state.methods : []).forEach(function (entry) { if (entry.code === method) needs = entry.needsReference; });
    byId("collect-evidence-hint").textContent = needs
      ? "required for " + method + " — the number you can read back"
      : "optional for cash; the row will say “no reference given”";
  });
  byId("code-run").addEventListener("click", runCode);

  byId("collect-form").addEventListener("submit", function (event) {
    event.preventDefault();
    post("api/collection", {
      actor: actor(),
      invoice: byId("collect-invoice").value,
      amount: byId("collect-amount").value,
      method: byId("collect-method").value,
      collectedOn: byId("collect-date").value,
      evidence: byId("collect-evidence").value,
      note: byId("collect-note").value
    }, "Recorded under " + actor() + ".").then(function () {
      byId("collect-evidence").value = "";
      byId("collect-note").value = "";
      drawCollectState();
    });
  });

  byId("invoice-form").addEventListener("submit", function (event) {
    event.preventDefault();
    post("api/invoice", {
      actor: actor(),
      invoice: byId("inv-ref").value,
      customer: byId("inv-customer").value,
      amount: byId("inv-amount").value,
      raisedOn: byId("inv-raised").value,
      dueOn: byId("inv-due").value,
      note: byId("inv-note").value
    }, "Invoice put on the register.").then(function () {
      byId("invoice-form").reset();
      byId("inv-raised").value = state ? state.today : "";
    });
  });

  byId("reversal-form").addEventListener("submit", function (event) {
    event.preventDefault();
    post("api/reversal", {
      actor: actor(),
      supersedes: parseInt(byId("rev-row").value, 10),
      reason: byId("rev-reason").value
    }, "Reversal appended; both rows stay on the register.").then(function () {
      byId("rev-reason").value = "";
    });
  });

  byId("reconcile-form").addEventListener("submit", function (event) {
    event.preventDefault();
    post("api/reconciliation", {
      actor: actor(),
      confirms: parseInt(byId("rec-row").value, 10),
      source: byId("rec-source").value,
      note: ""
    }, "Reconciliation appended. Still an attestation, by a second person.").then(function () {
      byId("rec-source").value = "";
    });
  });

  byId("void-form").addEventListener("submit", function (event) {
    event.preventDefault();
    post("api/void", {
      actor: actor(),
      invoice: byId("void-invoice").value,
      reason: byId("void-reason").value
    }, "Void appended; the invoice row stays on the register.").then(function () {
      byId("void-reason").value = "";
    });
  });

  byId("firm-save").addEventListener("click", function () {
    api("PUT", "api/firm", {
      actor: actor(),
      name: byId("f-name").value,
      currency: byId("f-currency").value,
      categoryCode: byId("f-mcc").value,
      terminal: byId("f-terminal").value
    }).then(function () { return loadState(); }).then(function () {
      drawSettings();
      flash("The firm's settings are saved.", "ok");
    }).catch(fail);
  });

  byId("upi-save").addEventListener("click", function () {
    api("PUT", "api/payee", {
      actor: actor(), rail: "upi",
      upi: { vpa: byId("u-vpa").value, name: byId("u-name").value }
    }).then(function () { return loadState(); }).then(function () {
      drawSettings();
      flash("The UPI address is saved, and a row saying so is on the register. Any earlier test of a code is cleared.", "ok");
    }).catch(fail);
  });

  byId("q-obj-add").addEventListener("click", function () {
    var id = byId("q-obj-id").value.trim();
    var value = byId("q-obj-value").value.trim();
    if (!id || !value) { flash("An account object needs both an identifier and a value.", "bad"); return; }
    qrphObjects.push({ id: id, value: value });
    byId("q-obj-id").value = "";
    byId("q-obj-value").value = "";
    drawQRPHObjects();
    flash("");
  });

  byId("qrph-save").addEventListener("click", function () {
    api("PUT", "api/payee", {
      actor: actor(), rail: "qrph",
      qrph: {
        accountTemplate: byId("q-template").value,
        merchantName: byId("q-merchant").value,
        merchantCity: byId("q-city").value,
        accountObjects: qrphObjects
      }
    }).then(function () { return loadState(); }).then(function () {
      drawSettings();
      flash("The merchant identity is saved, and a row saying so is on the register.", "ok");
    }).catch(fail);
  });

  byId("proof-save").addEventListener("click", function () {
    api("PUT", "api/proof", {
      actor: actor(), rail: byId("p-rail").value, app: byId("p-app").value, proven: true
    }).then(function () { return loadState(); }).then(function () {
      drawSettings();
      flash("Recorded. That is one person's test of one code, and the interface will say exactly that.", "ok");
    }).catch(fail);
  });

  byId("roster-save").addEventListener("click", function () {
    api("PUT", "api/actor", {
      name: byId("r-name").value, role: byId("r-role").value, active: true
    }).then(function () { return loadState(); }).then(function () {
      byId("r-name").value = "";
      drawSettings();
      flash("Roster updated.", "ok");
    }).catch(fail);
  });

  /* ---------- first paint ---------- */

  loadState().then(function (payload) {
    var today = payload.today;
    byId("asof").value = today;
    byId("board-day").value = payload.days.length ? payload.days[0] : today;
    byId("spread-to").value = today;
    byId("collect-date").value = today;
    byId("inv-raised").value = today;
    var from = new Date(today + "T00:00:00Z");
    from.setUTCDate(from.getUTCDate() - 13);
    byId("spread-from").value = from.toISOString().slice(0, 10);
    byId("collect-method").dispatchEvent(new Event("change"));
    return loadDues();
  }).then(function () {
    return loadLedger();
  }).then(function () {
    show("board");
  }).catch(fail);
})();
