// Command basic demonstrates opening an HP 34401A multimeter and taking a
// dc voltage reading.
package main

import (
	"fmt"
	"log"

	"github.com/JaimeMaertz/hp34401a"
)

func main() {
	dmm, err := hp34401a.New("multimeter", 22)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer dmm.Close()

	id, err := dmm.GetID()
	if err != nil {
		log.Fatalf("get id: %v", err)
	}
	fmt.Println("ID:", id)

	voltage, err := dmm.MeasureDCVoltage("10", "DEF")
	if err != nil {
		log.Fatalf("measure dc voltage: %v", err)
	}
	fmt.Printf("DC Voltage: %g V\n", voltage)
}
