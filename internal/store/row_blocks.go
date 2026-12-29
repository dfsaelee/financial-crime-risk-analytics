package store

import (
	"context"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	rowBlockBits       = 4096
	rowBlockBytes      = rowBlockBits / 8
	rowBlockQueryBatch = 10000
	expectedCSVHeader  = "row,time,sender,recipient,currency,amount,received,receiving_currency,format"
)

func rowBlockPos(row int64) (blockID int64, byteIdx int, mask byte) {
	blockID = row >> 12
	offset := int(row & (rowBlockBits - 1))
	return blockID, offset >> 3, 1 << (offset & 7)
}

type rowBlocks map[int64]*[rowBlockBytes]byte

func (b rowBlocks) add(row int64) error {
	if row < 0 {
		return errors.New("negative source row ID")
	}
	blockID, byteIdx, mask := rowBlockPos(row)
	block := b[blockID]
	if block == nil {
		block = &[rowBlockBytes]byte{}
		b[blockID] = block
	}
	block[byteIdx] |= mask
	return nil
}

func (b rowBlocks) has(row int64) bool {
	if row < 0 {
		return false
	}
	blockID, byteIdx, mask := rowBlockPos(row)
	block := b[blockID]
	if block == nil {
		return false
	}
	return (block[byteIdx] & mask) != 0
}

func (b rowBlocks) sortedIDs() []int64 {
	ids := make([]int64, 0, len(b))
	for id := range b {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (b rowBlocks) setCount() int64 {
	var total int64
	for _, block := range b {
		for _, v := range block {
			total += int64(bits.OnesCount8(v))
		}
	}
	return total
}

type rowQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (b rowBlocks) fetchExistingAndCheck(ctx context.Context, q rowQuerier, source string) (map[int64][rowBlockBytes]byte, error) {
	if len(b) == 0 {
		return nil, nil
	}
	ids := b.sortedIDs()
	existing := make(map[int64][rowBlockBytes]byte)
	for start := 0; start < len(ids); start += rowBlockQueryBatch {
		end := min(start+rowBlockQueryBatch, len(ids))
		rows, err := q.Query(ctx, `SELECT block_id, bits FROM processed_row_blocks
			WHERE source_sha256=$1 AND block_id=ANY($2)`, source, ids[start:end])
		if err != nil {
			return nil, fmt.Errorf("check processed row blocks: %w", err)
		}
		for rows.Next() {
			var blockID int64
			var raw []byte
			if err := rows.Scan(&blockID, &raw); err != nil {
				rows.Close()
				return nil, err
			}
			if len(raw) != rowBlockBytes {
				rows.Close()
				return nil, fmt.Errorf("invalid row block length %d for block %d", len(raw), blockID)
			}
			incoming := b[blockID]
			for i := 0; i < rowBlockBytes; i++ {
				if (raw[i] & incoming[i]) != 0 {
					rows.Close()
					return nil, ErrRowConflict
				}
			}
			var saved [rowBlockBytes]byte
			copy(saved[:], raw)
			existing[blockID] = saved
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return existing, nil
}

func (b rowBlocks) mergeAndUpsert(ctx context.Context, tx pgx.Tx, source string) error {
	existing, err := b.fetchExistingAndCheck(ctx, tx, source)
	if err != nil {
		return err
	}
	// Ascending block order keeps row-lock order consistent across concurrent publishes.
	ids := b.sortedIDs()
	batch := &pgx.Batch{}
	for _, blockID := range ids {
		merged := *b[blockID]
		if prev, ok := existing[blockID]; ok {
			for i := 0; i < rowBlockBytes; i++ {
				merged[i] |= prev[i]
			}
		}
		batch.Queue(`INSERT INTO processed_row_blocks(source_sha256, block_id, bits)
			VALUES ($1,$2,$3)
			ON CONFLICT (source_sha256, block_id) DO UPDATE SET bits=EXCLUDED.bits`,
			source, blockID, merged[:])
	}
	br := tx.SendBatch(ctx, batch)
	for range ids {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("upsert processed row blocks: %w", err)
		}
	}
	if err := br.Close(); err != nil {
		return fmt.Errorf("upsert processed row blocks: %w", err)
	}
	return nil
}

func sourceLockKey(source string) (int32, error) {
	if len(source) != 64 || source != strings.ToLower(source) {
		return 0, errors.New("expected lowercase source SHA-256")
	}
	raw, err := hex.DecodeString(source)
	if err != nil || len(raw) != 32 {
		return 0, errors.New("expected lowercase source SHA-256")
	}
	return int32(binary.BigEndian.Uint32(raw[:4])), nil
}

type selectedPayment struct {
	row               int64
	eventTime         time.Time
	sender            string
	recipient         string
	currency          string
	amount            int64
	received          int64
	receivingCurrency string
	format            string
}

func scanInputCSV(path string, wanted map[int64]float64) (rowBlocks, map[int64]selectedPayment, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil || strings.Join(header, ",") != expectedCSVHeader {
		return nil, nil, errors.New("invalid staged CSV header")
	}
	blocks := make(rowBlocks)
	var payments map[int64]selectedPayment
	if wanted != nil {
		payments = make(map[int64]selectedPayment, len(wanted))
	}
	for {
		fields, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if len(fields) != 9 {
			return nil, nil, errors.New("invalid staged transaction row")
		}
		row, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil || row < 0 {
			return nil, nil, errors.New("invalid source row ID")
		}
		if err := blocks.add(row); err != nil {
			return nil, nil, err
		}
		if wanted == nil {
			continue
		}
		if _, need := wanted[row]; !need {
			continue
		}
		if _, dup := payments[row]; dup {
			return nil, nil, fmt.Errorf("duplicate selected row %d in staged input", row)
		}
		at, err := time.Parse("2006-01-02 15:04", fields[1])
		if err != nil {
			return nil, nil, err
		}
		amount, err := strconv.ParseInt(fields[5], 10, 64)
		if err != nil || amount < 0 {
			return nil, nil, errors.New("invalid amount in millionths")
		}
		received, err := strconv.ParseInt(fields[6], 10, 64)
		if err != nil || received < 0 {
			return nil, nil, errors.New("invalid received amount in millionths")
		}
		payments[row] = selectedPayment{
			row:               row,
			eventTime:         at,
			sender:            fields[2],
			recipient:         fields[3],
			currency:          fields[4],
			amount:            amount,
			received:          received,
			receivingCurrency: fields[7],
			format:            fields[8],
		}
	}
	if wanted != nil && len(payments) != len(wanted) {
		return nil, nil, fmt.Errorf("matched %d of %d selected payments", len(payments), len(wanted))
	}
	return blocks, payments, nil
}
