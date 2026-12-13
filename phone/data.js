// Hisab app data file - sample only, no real Tally data.
// Every total here is computed from the rows in this file.
window.HISAB_DATA = {
  "app_name": "Munshiji",
  "company": "Sample Traders (Demo Data)",
  "is_sample": true,
  "generated_at": "2026-12-09 17:58",
  "fin_year": "Apr 2026 - Mar 2027",
  "tiles": {
    "sales_mtd": 43100,
    "sales_mtd_prev": 0,
    "receivables": 70300,
    "cash_bank": 160400,
    "profit_mtd": 28900,
    "profit_mtd_prev": 0
  },
  "sales_monthly": [
    {
      "month": "Nov",
      "amount": 43100
    }
  ],
  "sales_by_ledger": [
    {
      "name": "Agarwal & Sons",
      "amount": 24500
    },
    {
      "name": "Metro Traders",
      "amount": 18600
    }
  ],
  "purchases_monthly": [
    {
      "month": "Nov",
      "amount": 14200
    }
  ],
  "debtors": {
    "total": 70300,
    "ageing": {
      "b0_30": 70300,
      "b31_60": 0,
      "b61_90": 0,
      "b90p": 0
    },
    "parties": [
      {
        "name": "Agarwal & Sons",
        "total": 38500,
        "b0_30": 38500,
        "b31_60": 0,
        "b61_90": 0,
        "b90p": 0,
        "bills": []
      },
      {
        "name": "Sharma Traders",
        "total": 22700,
        "b0_30": 22700,
        "b31_60": 0,
        "b61_90": 0,
        "b90p": 0,
        "bills": []
      },
      {
        "name": "Metro Traders",
        "total": 9100,
        "b0_30": 9100,
        "b31_60": 0,
        "b61_90": 0,
        "b90p": 0,
        "bills": []
      }
    ]
  },
  "creditors": {
    "total": 21800,
    "ageing": {
      "b0_30": 21800,
      "b31_60": 0,
      "b61_90": 0,
      "b90p": 0
    },
    "parties": [
      {
        "name": "Gupta & Co",
        "total": 18400,
        "b0_30": 18400,
        "b31_60": 0,
        "b61_90": 0,
        "b90p": 0,
        "bills": []
      },
      {
        "name": "Singh Transport",
        "total": 3400,
        "b0_30": 3400,
        "b31_60": 0,
        "b61_90": 0,
        "b90p": 0,
        "bills": []
      }
    ]
  },
  "cash_bank": [
    {
      "name": "HDFC Bank",
      "amount": 152000
    },
    {
      "name": "Cash",
      "amount": 8400
    }
  ],
  "expenses": [
    {
      "group": "Direct Expenses",
      "ledgers": [
        {
          "name": "Freight Inward",
          "amount": 3400
        }
      ]
    },
    {
      "group": "Indirect Expenses",
      "ledgers": [
        {
          "name": "Rent",
          "amount": 12000
        },
        {
          "name": "Electricity",
          "amount": 2100
        }
      ]
    }
  ],
  "stock": [
    {
      "item": "Steel Rod 12mm",
      "qty": "40 kg",
      "rate": 800,
      "value": 32000
    },
    {
      "item": "MS Angle",
      "qty": "50 kg",
      "rate": 400,
      "value": 20000
    }
  ],
  "pnl": {
    "income": [
      {
        "name": "Sales",
        "amount": 43100
      }
    ],
    "expense": [
      {
        "name": "Purchases",
        "amount": 14200
      },
      {
        "name": "Freight Inward",
        "amount": 3400
      },
      {
        "name": "Rent",
        "amount": 12000
      },
      {
        "name": "Electricity",
        "amount": 2100
      }
    ],
    "gross_profit": 28900,
    "net_profit": 11400
  },
  "balance_sheet": {
    "assets": [
      {
        "name": "Agarwal & Sons",
        "amount": 38500
      },
      {
        "name": "Sharma Traders",
        "amount": 22700
      },
      {
        "name": "Metro Traders",
        "amount": 9100
      },
      {
        "name": "HDFC Bank",
        "amount": 152000
      },
      {
        "name": "Cash",
        "amount": 8400
      },
      {
        "name": "Steel Rod 12mm",
        "amount": 32000
      },
      {
        "name": "MS Angle",
        "amount": 20000
      }
    ],
    "liabilities": [
      {
        "name": "Gupta & Co",
        "amount": 18400
      },
      {
        "name": "Singh Transport",
        "amount": 3400
      },
      {
        "name": "Capital",
        "amount": 249500
      },
      {
        "name": "Profit",
        "amount": 11400
      }
    ]
  },
  "trial_balance": [
    {
      "name": "Agarwal & Sons",
      "group": "Sundry Debtors",
      "dr": 38500,
      "cr": 0
    },
    {
      "name": "Sharma Traders",
      "group": "Sundry Debtors",
      "dr": 22700,
      "cr": 0
    },
    {
      "name": "Metro Traders",
      "group": "Sundry Debtors",
      "dr": 9100,
      "cr": 0
    },
    {
      "name": "Gupta & Co",
      "group": "Sundry Creditors",
      "dr": 0,
      "cr": 18400
    },
    {
      "name": "Singh Transport",
      "group": "Sundry Creditors",
      "dr": 0,
      "cr": 3400
    },
    {
      "name": "HDFC Bank",
      "group": "Bank Accounts",
      "dr": 152000,
      "cr": 0
    },
    {
      "name": "Cash",
      "group": "Cash-in-Hand",
      "dr": 8400,
      "cr": 0
    },
    {
      "name": "Steel Rod 12mm",
      "group": "Stock-in-Hand",
      "dr": 32000,
      "cr": 0
    },
    {
      "name": "MS Angle",
      "group": "Stock-in-Hand",
      "dr": 20000,
      "cr": 0
    },
    {
      "name": "Sales",
      "group": "Sales Accounts",
      "dr": 0,
      "cr": 43100
    },
    {
      "name": "Purchases",
      "group": "Purchase Accounts",
      "dr": 14200,
      "cr": 0
    },
    {
      "name": "Freight Inward",
      "group": "Direct Expenses",
      "dr": 3400,
      "cr": 0
    },
    {
      "name": "Rent",
      "group": "Indirect Expenses",
      "dr": 12000,
      "cr": 0
    },
    {
      "name": "Electricity",
      "group": "Indirect Expenses",
      "dr": 2100,
      "cr": 0
    },
    {
      "name": "Capital",
      "group": "Capital Account",
      "dr": 0,
      "cr": 249500
    }
  ],
  "recent_vouchers": [
    {
      "type": "GST INVOICE",
      "no": "GS/1042",
      "date": "28-Nov-2026",
      "party": "Agarwal & Sons",
      "amount": 24500
    },
    {
      "type": "Receipt",
      "no": "RE/0881",
      "date": "28-Nov-2026",
      "party": "Sharma Traders",
      "amount": 12000
    },
    {
      "type": "FREIGHT",
      "no": "FR/0142",
      "date": "28-Nov-2026",
      "party": "Singh Transport",
      "amount": 3400
    },
    {
      "type": "GST INVOICE",
      "no": "GS/1039",
      "date": "26-Nov-2026",
      "party": "Metro Traders",
      "amount": 18600
    },
    {
      "type": "InterState Purchase",
      "no": "IN/0511",
      "date": "26-Nov-2026",
      "party": "Gupta & Co",
      "amount": 14200
    },
    {
      "type": "PAYMENT",
      "no": "PA/0722",
      "date": "26-Nov-2026",
      "party": "Gupta & Co",
      "amount": 9000
    },
    {
      "type": "Delivery Note",
      "no": "DN/0031",
      "date": "24-Nov-2026",
      "party": "Agarwal & Sons",
      "amount": 11300
    },
    {
      "type": "Receipt",
      "no": "RE/0876",
      "date": "24-Nov-2026",
      "party": "Metro Traders",
      "amount": 7600
    }
  ],
  "dash": {
    "counts": {
      "sales": 2,
      "purchase": 1,
      "bank_receipt": 2,
      "payment": 1,
      "party_ledger": 8
    },
    "books": {
      "vouchers": [
        {
          "ymd": "20261128",
          "date": "28-Nov-2026",
          "type": "GST INVOICE",
          "no": "GS/1042",
          "party": "Agarwal & Sons",
          "amount": 24500,
          "bucket": "sales"
        },
        {
          "ymd": "20261128",
          "date": "28-Nov-2026",
          "type": "Receipt",
          "no": "RE/0881",
          "party": "Sharma Traders",
          "amount": 12000,
          "bucket": "bank_receipt"
        },
        {
          "ymd": "20261128",
          "date": "28-Nov-2026",
          "type": "FREIGHT",
          "no": "FR/0142",
          "party": "Singh Transport",
          "amount": 3400,
          "bucket": "other"
        },
        {
          "ymd": "20261126",
          "date": "26-Nov-2026",
          "type": "GST INVOICE",
          "no": "GS/1039",
          "party": "Metro Traders",
          "amount": 18600,
          "bucket": "sales"
        },
        {
          "ymd": "20261126",
          "date": "26-Nov-2026",
          "type": "InterState Purchase",
          "no": "IN/0511",
          "party": "Gupta & Co",
          "amount": 14200,
          "bucket": "purchase"
        },
        {
          "ymd": "20261126",
          "date": "26-Nov-2026",
          "type": "PAYMENT",
          "no": "PA/0722",
          "party": "Gupta & Co",
          "amount": 9000,
          "bucket": "payment"
        },
        {
          "ymd": "20261124",
          "date": "24-Nov-2026",
          "type": "Delivery Note",
          "no": "DN/0031",
          "party": "Agarwal & Sons",
          "amount": 11300,
          "bucket": "other"
        },
        {
          "ymd": "20261124",
          "date": "24-Nov-2026",
          "type": "Receipt",
          "no": "RE/0876",
          "party": "Metro Traders",
          "amount": 7600,
          "bucket": "bank_receipt"
        }
      ],
      "type_counts": [
        {
          "type": "GST INVOICE",
          "count": 2,
          "amount": 43100
        },
        {
          "type": "Receipt",
          "count": 2,
          "amount": 19600
        },
        {
          "type": "Delivery Note",
          "count": 1,
          "amount": 11300
        },
        {
          "type": "FREIGHT",
          "count": 1,
          "amount": 3400
        },
        {
          "type": "InterState Purchase",
          "count": 1,
          "amount": 14200
        },
        {
          "type": "PAYMENT",
          "count": 1,
          "amount": 9000
        }
      ],
      "party_balances": [
        {
          "name": "Agarwal & Sons",
          "vouchers": 2,
          "amount": 35800,
          "group": "Sundry Debtors",
          "dr": 38500,
          "cr": 0,
          "balance": 38500,
          "has_balance": true
        },
        {
          "name": "Gupta & Co",
          "vouchers": 2,
          "amount": 23200,
          "group": "Sundry Creditors",
          "dr": 0,
          "cr": 18400,
          "balance": -18400,
          "has_balance": true
        },
        {
          "name": "Metro Traders",
          "vouchers": 2,
          "amount": 26200,
          "group": "Sundry Debtors",
          "dr": 9100,
          "cr": 0,
          "balance": 9100,
          "has_balance": true
        },
        {
          "name": "Sharma Traders",
          "vouchers": 1,
          "amount": 12000,
          "group": "Sundry Debtors",
          "dr": 22700,
          "cr": 0,
          "balance": 22700,
          "has_balance": true
        },
        {
          "name": "Singh Transport",
          "vouchers": 1,
          "amount": 3400,
          "group": "Sundry Creditors",
          "dr": 0,
          "cr": 3400,
          "balance": -3400,
          "has_balance": true
        }
      ],
      "totals": {
        "all": 100600,
        "count": 8,
        "sales": 43100,
        "purchase": 14200,
        "bank_receipt": 19600,
        "payment": 9000,
        "other": 14700,
        "debit": 70300,
        "credit": 21800,
        "from": "24-Nov-2026",
        "to": "28-Nov-2026"
      }
    }
  }
};
