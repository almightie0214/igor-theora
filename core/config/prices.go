package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Price is what a million tokens of a model cost in dollars, as the person wrote it down on Date.
type Price struct {
	Date   string `json:"date"`
	Input  string `json:"input"`
	Cached string `json:"cached_input"`
	Write  string `json:"cache_write"`
	Output string `json:"output"`
}

// Prices are by provider/model.
type Prices map[string]Price

// Check tells what is wrong with a price.
func (p Price) Check(name string) error {
	provider, model, _ := strings.Cut(name, "/")
	if _, err := time.Parse(time.DateOnly, p.Date); err != nil || provider == "" || model == "" {
		return lang.Errorf("제공자/모델 또는 기준일 오류: %s", name)
	}
	for _, s := range []string{p.Input, p.Cached, p.Write, p.Output} {
		if _, err := Micros(s); err != nil {
			return err
		}
	}
	return nil
}

// Cost is what these tokens cost in dollars. fresh is the input that no cache held and none took.
func (p Price) Cost(fresh, cached, written, output int) *big.Rat {
	total := new(big.Rat)
	for i, n := range []int{fresh, cached, written, output} {
		rate, _ := Micros([]string{p.Input, p.Cached, p.Write, p.Output}[i])
		total.Add(total, new(big.Rat).Mul(big.NewRat(int64(n), 1000000), big.NewRat(rate, 1000000)))
	}
	return total
}

func readPrices(home string) (raw map[string]json.RawMessage, err error) {
	var file struct {
		Prices json.RawMessage `json:"prices"`
	}
	if _, err = fileio.ReadJSON(filepath.Join(home, "config", "theora.json"), &file, false); errors.Is(err, os.ErrNotExist) || err == nil && file.Prices == nil {
		return map[string]json.RawMessage{}, nil
	}
	if err == nil && (json.Unmarshal(file.Prices, &raw) != nil || raw == nil) {
		err = lang.Errorf("prices 단가 형식 오류")
	}
	return raw, err
}

// ReadPrices reads what the person wrote down. A price that is wrong costs only its model, and wrong tells why.
func ReadPrices(home string) (prices Prices, wrong map[string]error, err error) {
	raw, err := readPrices(home)
	if err != nil {
		return nil, nil, err
	}
	prices, wrong = Prices{}, map[string]error{}
	for name, data := range raw {
		var p Price
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if d.Decode(&p) != nil {
			wrong[name] = lang.Errorf("prices 단가 형식 오류")
		} else if err := p.Check(name); err != nil {
			wrong[name] = err
		} else {
			prices[name] = p
		}
	}
	return prices, wrong, nil
}

// SavePrice writes down the price of a model, or forgets it without one.
func SavePrice(home, name string, price *Price) error {
	raw, err := readPrices(home)
	if err != nil {
		return err
	}
	if price == nil {
		delete(raw, name)
	} else {
		if err := price.Check(name); err != nil {
			return err
		}
		if raw[name], err = json.Marshal(price); err != nil {
			return err
		}
	}
	return saveSetting(home, "prices", raw)
}
