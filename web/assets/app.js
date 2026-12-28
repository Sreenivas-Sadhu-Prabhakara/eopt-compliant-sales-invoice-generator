/* EOPT Sales Invoice Generator — the local interface.
 *
 * Every rule lives in the Go package behind /api: the VAT breakdown, the
 * mandatory-field checks and the serial-number control. This file reads the
 * answers and draws them. It works nothing out for itself, so there is no
 * second copy of the arithmetic to drift out of step with the tested one.
 *
 * Nothing is built from innerHTML: a buyer's name, a note or a reason is
 * whatever the owner typed, and it enters the page as text, never as markup. */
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
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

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
        if (!response.ok) {
          var err = new Error((payload && payload.error) || ("the tool returned " + response.status));
          err.findings = payload && payload.findings;
          err.status = response.status;
          throw err;
        }
        return payload;
      });
    });
  }

  /* Money and quantities travel as decimal strings, never as JSON numbers, so
     nothing on the way can turn a peso amount into a float. Grouping is for
     the eye only: the string is never parsed back into arithmetic here. */
  function pesos(text) {
    var s = String(text === undefined || text === null ? "0.00" : text);
    var sign = "";
    if (s.charAt(0) === "-") { sign = "-"; s = s.slice(1); }
    var dot = s.indexOf(".");
    var whole = dot < 0 ? s : s.slice(0, dot);
    var frac = dot < 0 ? "" : s.slice(dot);
    var grouped = "";
    while (whole.length > 3) {
      grouped = "," + whole.slice(-3) + grouped;
      whole = whole.slice(0, -3);
    }
    return sign + whole + grouped + frac;
  }

  function option(select, value, label, disabled) {
    var o = el("option", null, label);
    o.value = value;
    if (disabled) o.disabled = true;
    select.appendChild(o);
    return o;
  }

  /* keepSelection refills a select and puts back the choice if it is still
     offered, so a reload after an invoice does not move the series. */
  function keepSelection(select, fill) {
    var was = select.value;
    clear(select);
    fill();
    if (was) {
      for (var i = 0; i < select.options.length; i++) {
        if (select.options[i].value === was && !select.options[i].disabled) {
          select.value = was;
          return;
        }
      }
    }
  }

  function debounce(fn, ms) {
    var timer = null;
    return function () {
      if (timer) clearTimeout(timer);
      timer = setTimeout(function () { timer = null; fn(); }, ms);
    };
  }

  /* ---------- state the page keeps ---------- */

  var state = null;        // the last /api/state payload
  var preview = null;      // the last /api/preview answer, or null
  var viewing = null;      // the entry open on the invoice sheet
  var backTab = "register"; // where the Back button returns to
  var tab = "new";

  function seriesByID(id) {
    if (!state) return null;
    for (var i = 0; i < state.series.length; i++) {
      if (state.series[i].id === id) return state.series[i];
    }
    return null;
  }

  function sellerReady() {
    return !!(state && state.seller && state.seller.registeredName && state.seller.tin && state.seller.address);
  }

  function vatSeller() { return !!(state && state.seller && state.seller.vatRegistered); }

  /* ---------- tabs ---------- */

  var panels = ["new", "register", "series", "summary", "settings"];

  function showTab(name) {
    tab = name;
    viewing = null;
    byId("panel-view").hidden = true;
    panels.forEach(function (p) { byId("panel-" + p).hidden = p !== name; });
    var buttons = document.querySelectorAll("[data-tab]");
    for (var i = 0; i < buttons.length; i++) {
      buttons[i].setAttribute("aria-pressed", buttons[i].getAttribute("data-tab") === name ? "true" : "false");
    }
    flash("");
    if (name === "register") loadRegister();
    if (name === "summary") loadSummary();
  }

  /* ---------- the whole-page refresh ---------- */

  function refresh() {
    return api("GET", "api/state").then(function (payload) {
      state = payload;
      paintState();
      if (tab === "register") loadRegister();
      if (tab === "summary") loadSummary();
      if (tab === "new") requestPreview();
    });
  }

  function paintState() {
    byId("data-file").textContent = state.dataFile;
    document.body.classList.toggle("novat", !vatSeller());

    var audit = byId("audit");
    clear(audit);
    audit.hidden = state.audit.length === 0;
    if (state.audit.length) {
      audit.appendChild(el("strong", null, "The data file does not match the tool's own rules. Nothing here was changed; check the file."));
      var list = el("ul");
      state.audit.forEach(function (line) { list.appendChild(el("li", null, line)); });
      audit.appendChild(list);
    }

    byId("new-empty").hidden = sellerReady() && state.series.length > 0;
    byId("d-threshold").textContent = pesos(state.params.buyerDetailThreshold);
    byId("p-legend-text").textContent = state.nonVatLegendText;

    keepSelection(byId("d-series"), function () {
      var usable = 0;
      state.series.forEach(function (u) {
        if (u.exhausted) {
          option(byId("d-series"), u.id, u.title + " " + u.firstText + "–" + u.lastText + " (used up)", true);
          return;
        }
        usable++;
        option(byId("d-series"), u.id, u.title + " " + u.firstText + "–" + u.lastText + " · next " + u.nextText);
      });
      if (!usable) option(byId("d-series"), "", "No series with numbers left", true);
    });

    keepSelection(byId("r-series"), function () {
      option(byId("r-series"), "", "Every series");
      state.series.forEach(function (u) {
        option(byId("r-series"), u.id, u.title + " " + u.firstText + "–" + u.lastText);
      });
    });

    if (!byId("s-title").options.length) {
      state.titles.forEach(function (t) { option(byId("s-title"), t, t); });
    }

    if (!byId("d-date").value) byId("d-date").value = state.today;
    paintNextNumber();
    paintSeries();
    paintSettings();
  }

  function paintNextNumber() {
    var u = seriesByID(byId("d-series").value);
    byId("d-next").textContent = u && !u.exhausted ? u.nextText : "—";
    var hint = byId("d-next-hint");
    if (!u) { hint.textContent = ""; return; }
    if (u.exhausted) {
      hint.textContent = "Every number of this series has been used. Register the next authorised series.";
    } else if (u.low) {
      hint.textContent = u.remaining + " numbers are left in this series.";
    } else {
      hint.textContent = u.remaining + " of " + (u.used + u.remaining) + " numbers are still unused.";
    }
  }

  /* ---------- the draft invoice ---------- */

  var categories = [
    ["vatable", "Vatable"],
    ["zero", "Zero-rated"],
    ["exempt", "VAT-exempt"]
  ];

  function addLine() {
    var body = byId("d-lines").querySelector("tbody");
    var row = el("tr");

    function cell(className, input) {
      var td = el("td", className);
      td.appendChild(input);
      row.appendChild(td);
      return input;
    }

    function box(type, max, placeholder) {
      var input = document.createElement("input");
      input.type = type;
      if (max) input.maxLength = max;
      if (placeholder) input.placeholder = placeholder;
      if (type === "text") input.autocomplete = "off";
      return input;
    }

    cell("desc", box("text", 200, "Goods sold or service rendered"));
    var qty = cell("q", box("text", 14, "1"));
    qty.inputMode = "decimal";
    cell("u", box("text", 20, "pc"));
    var price = cell("p", box("text", 16, "0.00"));
    price.inputMode = "decimal";
    var discount = cell("d", box("text", 16, "0.00"));
    discount.inputMode = "decimal";

    var cat = document.createElement("select");
    categories.forEach(function (c) { option(cat, c[0], c[1]); });
    var catCell = el("td", "c vatonly");
    catCell.appendChild(cat);
    row.appendChild(catCell);

    row.appendChild(el("td", "num amount", "—"));

    var remove = el("button", "linkbtn", "Remove");
    remove.type = "button";
    remove.addEventListener("click", function () {
      row.parentNode.removeChild(row);
      if (!body.children.length) addLine();
      requestPreview();
    });
    var last = el("td");
    last.appendChild(remove);
    row.appendChild(last);

    body.appendChild(row);
    return row;
  }

  function lineRows() {
    return Array.prototype.slice.call(byId("d-lines").querySelectorAll("tbody tr"));
  }

  /* readDraft builds exactly the shape the API accepts: the server rejects a
     body with any field it does not know. */
  function readDraft() {
    return {
      date: byId("d-date").value,
      buyer: {
        name: byId("d-buyer-name").value,
        tin: byId("d-buyer-tin").value,
        address: byId("d-buyer-address").value,
        vatRegistered: byId("d-buyer-vat").checked
      },
      terms: byId("d-terms").value,
      pricesIncludeVat: byId("d-inclusive").checked,
      lines: lineRows().map(function (row) {
        return {
          description: row.querySelector("td.desc input").value,
          unit: row.querySelector("td.u input").value,
          qty: row.querySelector("td.q input").value,
          unitPrice: row.querySelector("td.p input").value,
          discount: row.querySelector("td.d input").value,
          category: vatSeller() ? row.querySelector("td.c select").value : ""
        };
      }),
      note: byId("d-note").value,
      withholding: byId("d-withholding").value,
      cwtRate: byId("d-withholding").value === "yes" ? byId("d-cwt-rate").value : ""
    };
  }

  /* The withholding answer belongs to one buyer, so it is asked again when the
     buyer changes. */
  function clearWithholding() {
    byId("d-withholding").value = "";
    byId("d-cwt-rate").value = "";
    byId("d-cwt-wrap").hidden = true;
  }

  function clearDraft() {
    ["d-buyer-name", "d-buyer-tin", "d-buyer-address", "d-terms", "d-note"].forEach(function (id) {
      byId(id).value = "";
    });
    byId("d-buyer-vat").checked = false;
    clearWithholding();
    byId("d-date").value = state ? state.today : "";
    clear(byId("d-lines").querySelector("tbody"));
    addLine();
    requestPreview();
  }

  function findingItem(level, message, basis) {
    var item = el("li", level);
    item.appendChild(el("span", "lvl", level === "block" ? "fix" : level));
    item.appendChild(document.createTextNode(message));
    if (basis) item.appendChild(el("span", "basis", basis));
    return item;
  }

  function paintTotals(totals) {
    var body = byId("d-totals").querySelector("tbody");
    clear(body);
    function row(label, value, className) {
      var tr = el("tr", className);
      tr.appendChild(el("td", null, label));
      tr.appendChild(el("td", "num", "₱" + pesos(value)));
      body.appendChild(tr);
    }
    if (!totals) { row("Total due", "0.00", "total"); return; }
    if (vatSeller()) {
      row("VATable sales", totals.vatableSales, "sub");
      row("VAT (" + totals.vatRate + "%)", totals.vat, "sub");
      if (totals.zeroRatedSales !== "0.00") row("Zero-rated sales", totals.zeroRatedSales, "sub");
      if (totals.exemptSales !== "0.00") row("VAT-exempt sales", totals.exemptSales, "sub");
    }
    row("Total amount due", totals.totalDue, "total");
    if (totals.netPayable) {
      row(state.cwtLine.label, totals.cwt, "sub");
      row("Net amount payable", totals.netPayable, "total");
    }
  }

  function paintPreview() {
    var list = byId("d-findings");
    clear(list);
    paintNextNumber();

    if (!preview) {
      list.appendChild(findingItem("block", "Choose a series with numbers left, then fill in the invoice.", null));
      paintTotals(null);
      byId("d-issue").disabled = true;
      return;
    }

    preview.findings.forEach(function (f) {
      list.appendChild(findingItem(f.level, f.message, f.basis));
    });
    if (!preview.blocked) {
      list.appendChild(findingItem("pass", "Nothing this tool checks for is missing. This invoice will take number " + preview.numberText + ".", "NIRC Sec. 113 and 237, as amended by RA 11976"));
    }

    lineRows().forEach(function (row, i) {
      var cell = row.querySelector("td.amount");
      var amount = preview.amounts && preview.amounts[i];
      cell.textContent = amount === undefined ? "—" : "₱" + pesos(amount);
    });

    paintTotals(preview.totals);
    byId("d-issue").disabled = preview.blocked || !preview.number;
  }

  function requestPreview() {
    var id = byId("d-series").value;
    if (!id) { preview = null; paintPreview(); return; }
    api("POST", "api/preview", { seriesId: id, expect: 0, draft: readDraft() }).then(function (payload) {
      preview = payload;
      paintPreview();
    }).catch(function (err) {
      preview = null;
      paintPreview();
      fail(err);
    });
  }

  var requestPreviewSoon = debounce(requestPreview, 250);

  function issue() {
    if (!preview || !preview.number) return;
    var id = byId("d-series").value;
    api("POST", "api/issue", { seriesId: id, expect: preview.number, draft: readDraft() }).then(function (payload) {
      flash("Invoice " + payload.numberText + " is on the record.", "ok");
      clearDraft();
      backTab = "new";
      return refresh().then(function () { showEntry(payload); });
    }).catch(function (err) {
      fail(err);
      if (err.status === 409) refresh();
    });
  }

  /* ---------- one invoice, as it is printed ---------- */

  /* serial writes a number the way the series prints it. The server sends the
     one number that matters (numberText); this is only for the two ends of the
     range in the footnote. */
  function serial(s, n) {
    var digits = String(n);
    while (digits.length < s.width) digits = "0" + digits;
    return s.prefix + digits;
  }

  function band(sheet, text, className) {
    sheet.appendChild(el("div", className ? "band " + className : "band", text));
  }

  function sheetOf(resp) {
    var e = resp.entry, s = resp.series, t = e.totals;
    var sheet = el("div", "sheet");

    if (e.status === "cancelled") {
      band(sheet, "CANCELLED on " + e.cancelledOn + " — " + e.reason + ". The number stays used; a corrected invoice is issued on the next number.", "void");
    } else if (e.status === "spoiled") {
      band(sheet, "SPOILED PAGE — " + e.reason + ". No sale was made on this number.", "void");
    }
    if (s.source === "atp") {
      band(sheet, "A working copy for your own records. The page printed under Authority to Print " + s.authorityNo + " is the invoice the buyer is given.", "working");
    } else {
      band(sheet, "Printed from the computerised system registered under Acknowledgement Certificate " + s.authorityNo + ".");
    }

    var head = el("div", "head");
    var seller = el("div", "seller");
    seller.appendChild(el("div", "name", e.seller.registeredName));
    if (e.seller.tradeName) seller.appendChild(el("p", null, "trading as " + e.seller.tradeName));
    seller.appendChild(el("p", null, e.seller.address));
    seller.appendChild(el("p", "tin", "TIN " + e.seller.tin + (e.seller.vatRegistered ? " · VAT-registered" : " · Non-VAT")));
    head.appendChild(seller);

    var docid = el("div", "docid");
    docid.appendChild(el("div", "title", s.title));
    docid.appendChild(el("div", "no", "No. " + resp.numberText));
    docid.appendChild(el("div", "date", "Date " + e.date));
    if (e.terms) docid.appendChild(el("div", "date", "Terms " + e.terms));
    head.appendChild(docid);
    sheet.appendChild(head);

    var dl = el("dl", "buyer");
    function pair(label, value) {
      dl.appendChild(el("dt", null, label));
      dl.appendChild(el("dd", null, value || "—"));
    }
    pair("Sold to", e.buyer.name);
    pair("TIN", e.buyer.tin);
    pair("Address", e.buyer.address);
    sheet.appendChild(dl);

    if (e.lines.length) {
      var wrap = el("div", "tablewrap");
      var table = el("table", "breakdown");
      var head2 = el("tr");
      ["Description", "Qty", "Unit", "Unit price", "Amount"].forEach(function (h, i) {
        head2.appendChild(el("th", i === 1 || i >= 3 ? "num" : null, h));
      });
      if (e.seller.vatRegistered) head2.insertBefore(el("th", "cat", "VAT"), head2.lastChild);
      var thead = el("thead");
      thead.appendChild(head2);
      table.appendChild(thead);
      var body = el("tbody");
      e.lines.forEach(function (l, i) {
        var tr = el("tr");
        tr.appendChild(el("td", null, l.description));
        tr.appendChild(el("td", "num", l.qty));
        tr.appendChild(el("td", null, l.unit));
        tr.appendChild(el("td", "num", pesos(l.unitPrice) + (l.discount !== "0.00" ? " less " + pesos(l.discount) : "")));
        if (e.seller.vatRegistered) tr.appendChild(el("td", "cat", l.category));
        tr.appendChild(el("td", "num", pesos(e.amounts[i])));
        body.appendChild(tr);
      });
      table.appendChild(body);
      wrap.appendChild(table);
      sheet.appendChild(wrap);
    }

    if (e.seller.vatRegistered) {
      var labels = el("div", "labels");
      if (t.exemptSales !== "0.00") labels.appendChild(el("span", null, "VAT-EXEMPT SALE"));
      if (t.zeroRatedSales !== "0.00") labels.appendChild(el("span", null, "ZERO-RATED SALE"));
      if (labels.children.length) sheet.appendChild(labels);
    }

    var totals = el("table", "breakdown totals");
    var tbody = el("tbody");
    function row(label, value, className) {
      var tr = el("tr", className);
      tr.appendChild(el("td", null, label));
      tr.appendChild(el("td", "num", "₱" + pesos(value)));
      tbody.appendChild(tr);
    }
    if (e.status === "spoiled") {
      row("No sale on this number", "0.00", "total");
    } else {
      if (e.seller.vatRegistered) {
        row("VATable sales", t.vatableSales, "sub");
        row("VAT (" + t.vatRate + "%)", t.vat, "sub");
        if (t.zeroRatedSales !== "0.00") row("Zero-rated sales", t.zeroRatedSales, "sub");
        if (t.exemptSales !== "0.00") row("VAT-exempt sales", t.exemptSales, "sub");
      }
      row("Total amount due", t.totalDue, "total");
      if (e.withholding === "yes") {
        row(state.cwtLine.label + " (" + e.cwtRate + "%)", t.cwt || "0.00", "sub");
        row("Net amount payable", t.netPayable || t.totalDue, "total");
      }
    }
    totals.appendChild(tbody);
    sheet.appendChild(totals);

    if (e.note) sheet.appendChild(el("p", "memo", e.note));

    var foot = el("div", "foot2");
    if (s.source === "atp") {
      foot.appendChild(el("p", null, "Authority to Print " + s.authorityNo + " dated " + s.authorityDate +
        " · series " + serial(s, s.from) + " to " + serial(s, s.to)));
      foot.appendChild(el("p", null, "Printed by " + (s.printer.name || "—") +
        (s.printer.tin ? ", TIN " + s.printer.tin : "") + (s.printer.address ? ", " + s.printer.address : "")));
      if (s.printer.accreditationNo) {
        foot.appendChild(el("p", null, "Printer's accreditation no. " + s.printer.accreditationNo +
          (s.printer.accreditationDate ? " dated " + s.printer.accreditationDate : "")));
      }
    } else {
      foot.appendChild(el("p", null, "Acknowledgement Certificate " + s.authorityNo + " dated " + s.authorityDate));
    }
    if (!e.seller.vatRegistered && state.params.nonVatLegend) {
      foot.appendChild(el("p", "legend", state.nonVatLegendText));
    }
    foot.appendChild(el("p", null, "Recorded " + e.recordedAt));
    sheet.appendChild(foot);
    return sheet;
  }

  function showEntry(resp) {
    viewing = resp;
    panels.forEach(function (p) { byId("panel-" + p).hidden = true; });
    var panel = byId("panel-view");
    panel.hidden = false;
    var holder = byId("sheet");
    clear(holder);
    holder.appendChild(sheetOf(resp));
    var e = resp.entry, open = e.status === "issued" && !e.withholding && e.date >= state.cwtLine.from;
    var note = byId("v-wh-note");
    note.hidden = !open;
    note.textContent = open ? "This invoice does not say whether the buyer withholds tax. Since " + state.cwtLine.from +
      " an invoice for a sale subject to creditable withholding shows that tax on its own line. If this buyer does withhold, " +
      "the seller corrects it with a credit memo, not by changing this invoice (Revenue Memorandum Circular No. 112-2026). " +
      "This tool does not issue credit memos. This note is not printed." : "";
    byId("v-cancel-form").hidden = resp.entry.status !== "issued";
    byId("v-reason").value = "";
  }

  function openEntry(seriesID, number) {
    backTab = tab;
    api("GET", "api/entry" + query({ series: seriesID, number: number })).then(showEntry).catch(fail);
  }

  function cancelViewed() {
    if (!viewing) return;
    api("POST", "api/cancel", {
      seriesId: viewing.entry.seriesId,
      number: viewing.entry.number,
      reason: byId("v-reason").value
    }).then(function (payload) {
      flash("Invoice " + payload.numberText + " is cancelled. Keep every copy of it with the booklet.", "ok");
      showEntry(payload);
      return refresh();
    }).catch(fail);
  }

  /* ---------- the register ---------- */

  function loadRegister() {
    var params = { series: byId("r-series").value, from: byId("r-from").value, to: byId("r-to").value };
    byId("r-csv").href = "api/register.csv" + query(params);
    api("GET", "api/entries" + query(params)).then(function (payload) {
      var body = byId("r-table").querySelector("tbody");
      clear(body);
      byId("r-empty").hidden = payload.rows.length > 0;
      byId("r-table").hidden = payload.rows.length === 0;
      payload.rows.forEach(function (r) {
        var tr = el("tr", r.status === "issued" ? null : "gone");
        tr.appendChild(el("td", "mono", r.numberText));
        tr.appendChild(el("td", null, r.date));
        var status = el("td");
        status.appendChild(el("span", "chip " + r.status, r.status));
        tr.appendChild(status);
        tr.appendChild(el("td", null, r.status === "issued" ? (r.buyer || "—") : r.reason));
        tr.appendChild(el("td", "num", r.status === "issued" ? "₱" + pesos(r.totalDue) : "—"));
        var open = el("button", "linkbtn", "Open");
        open.type = "button";
        open.addEventListener("click", function () { openEntry(r.seriesId, r.number); });
        var last = el("td");
        last.appendChild(open);
        tr.appendChild(last);
        body.appendChild(tr);
      });
    }).catch(fail);
  }

  /* ---------- the series ---------- */

  function paintSeries() {
    var holder = byId("s-list");
    clear(holder);
    byId("s-empty").hidden = state.series.length > 0;

    state.series.forEach(function (u) {
      var card = el("div", "series");
      var title = el("h3");
      title.appendChild(el("span", null, u.title));
      title.appendChild(el("span", "range", u.firstText + " – " + u.lastText));
      if (u.exhausted) title.appendChild(el("span", "chip bad", "used up"));
      else if (u.low) title.appendChild(el("span", "chip warn", "running low"));
      else title.appendChild(el("span", "chip ok", "in use"));
      card.appendChild(title);

      card.appendChild(el("p", "auth", (u.source === "atp" ? "Authority to Print " : "Acknowledgement Certificate ") +
        u.authorityNo + " dated " + u.authorityDate +
        (u.source === "atp" && u.printer.name ? " · printed by " + u.printer.name : "")));

      var bar = document.createElement("progress");
      bar.max = u.used + u.remaining;
      bar.value = u.used;
      card.appendChild(bar);

      var use = el("p", "use");
      use.appendChild(document.createTextNode("Used "));
      use.appendChild(el("strong", null, u.used));
      use.appendChild(document.createTextNode(" of " + (u.used + u.remaining) + " · "));
      if (u.exhausted) {
        use.appendChild(document.createTextNode("nothing left"));
      } else {
        use.appendChild(document.createTextNode("next "));
        use.appendChild(el("strong", null, u.nextText));
        use.appendChild(document.createTextNode(" · " + u.remaining + " left"));
      }
      card.appendChild(use);

      if (!u.exhausted) {
        var form = el("div", "inlineform");
        var field = el("div", "field");
        var label = el("label", null, "A page wasted before the sale");
        var reasonID = "spoil-" + u.id;
        label.setAttribute("for", reasonID);
        field.appendChild(label);
        var inp = el("div", "inp");
        var reason = document.createElement("input");
        reason.type = "text";
        reason.id = reasonID;
        reason.maxLength = 200;
        reason.placeholder = "Misprinted, torn, written wrongly…";
        inp.appendChild(reason);
        field.appendChild(inp);
        form.appendChild(field);
        var spoil = el("button", "btn ghost", "Record " + u.nextText + " as spoiled");
        spoil.type = "button";
        spoil.addEventListener("click", function () {
          api("POST", "api/spoil", { seriesId: u.id, expect: u.next, date: "", reason: reason.value })
            .then(function () {
              flash(u.nextText + " is recorded as a spoiled page, so the series has no unexplained hole.", "ok");
              return refresh();
            }).catch(fail);
        });
        form.appendChild(spoil);
        card.appendChild(form);
      }

      if (u.used === 0) {
        var remove = el("button", "btn ghost danger remove", "Remove this series");
        remove.type = "button";
        remove.addEventListener("click", function () {
          api("DELETE", "api/series" + query({ id: u.id })).then(function () {
            flash("The series was taken off the record. No number from it had been used.", "ok");
            return refresh();
          }).catch(fail);
        });
        card.appendChild(remove);
      }

      holder.appendChild(card);
    });
  }

  function paintSourceFields() {
    var atp = byId("s-source").value === "atp";
    byId("s-printer").hidden = !atp;
    byId("s-cas-note").hidden = atp;
    byId("s-authno-label").textContent = atp ? "ATP number" : "Acknowledgement Certificate control number";
  }

  function wholeNumber(id) {
    var raw = byId(id).value.trim();
    return raw === "" ? 0 : Number(raw);
  }

  function addSeries() {
    api("POST", "api/series", {
      title: byId("s-title").value,
      source: byId("s-source").value,
      prefix: byId("s-prefix").value,
      from: wholeNumber("s-from"),
      to: wholeNumber("s-to"),
      width: wholeNumber("s-width"),
      authorityNo: byId("s-authno").value,
      authorityDate: byId("s-authdate").value,
      printer: {
        name: byId("s-pname").value,
        tin: byId("s-ptin").value,
        address: byId("s-paddr").value,
        accreditationNo: byId("s-paccno").value,
        accreditationDate: byId("s-paccdate").value
      }
    }).then(function () {
      flash("The series is registered. Numbers will be issued from it in order.", "ok");
      ["s-prefix", "s-from", "s-to", "s-width", "s-authno", "s-authdate", "s-pname", "s-ptin", "s-paddr", "s-paccno", "s-paccdate"]
        .forEach(function (id) { byId(id).value = ""; });
      return refresh();
    }).catch(fail);
  }

  /* ---------- the sales summary ---------- */

  function loadSummary() {
    api("GET", "api/summary" + query({ from: byId("m-from").value, to: byId("m-to").value })).then(function (m) {
      var counts = byId("m-counts");
      clear(counts);
      [["Issued", m.issued], ["Cancelled", m.cancelled], ["Spoiled", m.spoiled]].forEach(function (c) {
        var box = el("div", "c");
        box.appendChild(el("div", "n", c[1]));
        box.appendChild(el("div", "l", c[0]));
        counts.appendChild(box);
      });

      var body = byId("m-table").querySelector("tbody");
      clear(body);
      function row(label, value, className) {
        var tr = el("tr", className);
        tr.appendChild(el("td", null, label));
        tr.appendChild(el("td", "num", "₱" + pesos(value)));
        body.appendChild(tr);
      }
      if (m.vatableSales !== "0.00" || m.vat !== "0.00") {
        row("VATable sales", m.vatableSales, "sub");
        row("Output VAT", m.vat, "sub");
      }
      if (m.zeroRatedSales !== "0.00") row("Zero-rated sales", m.zeroRatedSales, "sub");
      if (m.exemptSales !== "0.00") row("VAT-exempt sales", m.exemptSales, "sub");
      if (m.nonVatSales !== "0.00") row("Sales invoiced while not VAT-registered", m.nonVatSales, "sub");
      row("Total invoiced", m.totalDue, "total");

      var spans = byId("m-spans");
      clear(spans);
      if (!m.spans.length) {
        spans.appendChild(el("p", "empty", "No serial number was used in this period."));
        return;
      }
      var list = el("ul", "findings");
      m.spans.forEach(function (s) {
        list.appendChild(el("li", "info", s.title + ": " + s.firstText + " to " + s.lastText +
          " · " + s.count + (s.count === 1 ? " number" : " numbers")));
      });
      spans.appendChild(list);
    }).catch(fail);
  }

  /* ---------- the business and the figures ---------- */

  function paintSettings() {
    byId("b-name").value = state.seller.registeredName;
    byId("b-trade").value = state.seller.tradeName;
    byId("b-tin").value = state.seller.tin;
    byId("b-address").value = state.seller.address;
    byId("b-vat").value = state.seller.vatRegistered ? "vat" : "nonvat";
    fillParams(state.params);
  }

  function fillParams(p) {
    byId("p-vat").value = p.vatRate;
    byId("p-buyer").value = p.buyerDetailThreshold;
    byId("p-min").value = p.invoiceThreshold;
    byId("p-low").value = p.lowStock;
    byId("p-legend").checked = p.nonVatLegend;
  }

  function saveSeller() {
    api("PUT", "api/seller", {
      registeredName: byId("b-name").value,
      tradeName: byId("b-trade").value,
      tin: byId("b-tin").value,
      address: byId("b-address").value,
      vatRegistered: byId("b-vat").value === "vat"
    }).then(function (payload) {
      state = payload;
      paintState();
      flash("Your business details are saved. Invoices already issued keep the details they were issued under.", "ok");
      requestPreview();
    }).catch(fail);
  }

  function saveParams() {
    api("PUT", "api/params", {
      vatRate: byId("p-vat").value,
      buyerDetailThreshold: byId("p-buyer").value,
      invoiceThreshold: byId("p-min").value,
      lowStock: wholeNumber("p-low"),
      nonVatLegend: byId("p-legend").checked
    }).then(function (payload) {
      state = payload;
      paintState();
      flash("The figures are saved. The arithmetic and the checks now follow them.", "ok");
      requestPreview();
    }).catch(fail);
  }

  /* ---------- wiring ---------- */

  function on(id, event, handler) { byId(id).addEventListener(event, handler); }

  document.querySelectorAll("[data-tab]").forEach(function (button) {
    button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
  });

  byId("draft").addEventListener("submit", function (e) { e.preventDefault(); });
  byId("draft").addEventListener("input", requestPreviewSoon);
  byId("draft").addEventListener("change", requestPreview);
  on("d-series", "change", requestPreview);
  on("d-withholding", "change", function () { byId("d-cwt-wrap").hidden = byId("d-withholding").value !== "yes"; });
  ["d-buyer-name", "d-buyer-tin"].forEach(function (id) { on(id, "change", clearWithholding); });
  on("d-add-line", "click", function () { addLine(); });
  on("d-issue", "click", issue);
  on("d-clear", "click", clearDraft);

  on("v-print", "click", function () { window.print(); });
  on("v-back", "click", function () { showTab(backTab); });
  on("v-cancel", "click", cancelViewed);

  ["r-series", "r-from", "r-to"].forEach(function (id) { on(id, "change", loadRegister); });
  ["m-from", "m-to"].forEach(function (id) { on(id, "change", loadSummary); });

  on("s-source", "change", paintSourceFields);
  byId("s-form").addEventListener("submit", function (e) { e.preventDefault(); addSeries(); });
  byId("b-form").addEventListener("submit", function (e) { e.preventDefault(); saveSeller(); });
  byId("p-form").addEventListener("submit", function (e) { e.preventDefault(); saveParams(); });
  on("p-reset", "click", function () {
    fillParams(state.defaults);
    flash("The published values are back in the boxes. Save them to use them.", null);
  });

  addLine();
  paintSourceFields();
  refresh().catch(function (err) {
    flash("Could not reach the tool: " + (err.message || err) + ". Is it still running?", "bad");
  });
})();
