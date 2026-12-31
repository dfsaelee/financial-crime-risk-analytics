# How flow-v1 was trained

**Data:** six days of IBM's synthetic HI-Small file, September 1–6, 2022. That is 3,248,921 payments, 2,530 of them marked as laundering.

**Model:** gradient-boosted trees (scikit-learn) with 34 inputs: the amount, currency and payment format, plus what both accounts did earlier that day. It never sees account numbers, and labels are used only as training targets.

**Comparison:** each method picks 100 payments a day. This table shows how many of its picks were marked as laundering.

| Method | HI-Small, 2 busy days | HI-Medium, 10 days |
|---|---:|---:|
| Original model (18 inputs) | 54 of 200 | 219 of 1,000 |
| Alternating between both | 96 of 200 | 438 of 1,000 |
| flow-v1 (34 inputs) | 107 of 200 | 740 of 1,000 |

Alternating had won during tuning, so both models were frozen and tested on HI-Medium, a larger file not used before. flow-v1 won clearly.

Both files come from the same simulator, so this doesn't show how the model would do on real payments.

## Run it

Download `HI-Small_Trans.csv` from [Kaggle](https://www.kaggle.com/datasets/ealtman2019/ibm-transactions-for-anti-money-laundering-aml) into `data/`. With Python 3.12, from the repository root:

```powershell
python -m pip install -r scorer/flow-v1/requirements.txt
python training/train.py --data data/HI-Small_Trans.csv --output data/models
python training/evaluate.py --data data/HI-Small_Trans.csv --models data/models --days 2022-09-09 2022-09-10
```

This is a shorter version of the original experiment code. Its retrained flow-v1 gave the same scores as the shipped model on one day of 830,143 payments, and `evaluate.py` gave the HI-Small counts above. The ten-day HI-Medium test has not been rerun with it.
