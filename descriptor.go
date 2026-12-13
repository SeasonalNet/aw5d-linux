package main

import "errors"

const (
	vendorID  = 0x3402
	productID = 0x0406
	usagePage = 0xff01
	usage     = 0x01
	reportID  = 0x07
)

type hidItem struct {
	typ     byte
	tag     byte
	payload []byte
}

func hidItems(descriptor []byte) ([]hidItem, error) {
	items := make([]hidItem, 0)
	for offset := 0; offset < len(descriptor); {
		prefix := descriptor[offset]
		offset++
		if prefix == 0xfe {
			if offset+2 > len(descriptor) {
				return nil, errors.New("truncated HID long item")
			}
			size := int(descriptor[offset])
			tag := descriptor[offset+1]
			offset += 2
			if offset+size > len(descriptor) {
				return nil, errors.New("truncated HID long item payload")
			}
			items = append(items, hidItem{typ: 3, tag: tag, payload: descriptor[offset : offset+size]})
			offset += size
			continue
		}

		sizeCode := int(prefix & 0x03)
		size := sizeCode
		if sizeCode == 3 {
			size = 4
		}
		if offset+size > len(descriptor) {
			return nil, errors.New("truncated HID short item")
		}
		items = append(items, hidItem{
			typ:     (prefix >> 2) & 0x03,
			tag:     (prefix >> 4) & 0x0f,
			payload: descriptor[offset : offset+size],
		})
		offset += size
	}
	return items, nil
}

func itemValue(payload []byte) uint32 {
	var value uint32
	for index := len(payload) - 1; index >= 0; index-- {
		value = value<<8 | uint32(payload[index])
	}
	return value
}

func descriptorMatchesAW5D(descriptor []byte) bool {
	items, err := hidItems(descriptor)
	if err != nil {
		return false
	}

	type collection struct {
		page  uint32
		usage *uint32
	}
	type globalState struct {
		page     uint32
		reportID uint32
	}

	var currentPage uint32
	var currentReportID uint32
	var localUsages []uint32
	var collections []collection
	var globals []globalState

	for _, item := range items {
		value := itemValue(item.payload)
		switch item.typ {
		case 1: // Global
			switch item.tag {
			case 0: // Usage Page
				currentPage = value
			case 8: // Report ID
				currentReportID = value
			case 10: // Push
				globals = append(globals, globalState{page: currentPage, reportID: currentReportID})
			case 11: // Pop
				if len(globals) > 0 {
					state := globals[len(globals)-1]
					globals = globals[:len(globals)-1]
					currentPage = state.page
					currentReportID = state.reportID
				}
			}
		case 2: // Local
			if item.tag == 0 { // Usage
				localUsages = append(localUsages, value)
			}
		case 0: // Main
			switch item.tag {
			case 10: // Collection
				var localUsage *uint32
				if len(localUsages) > 0 {
					value := localUsages[len(localUsages)-1]
					localUsage = &value
				}
				collections = append(collections, collection{page: currentPage, usage: localUsage})
			case 12: // End Collection
				if len(collections) > 0 {
					collections = collections[:len(collections)-1]
				}
			case 11: // Feature
				for _, active := range collections {
					if active.page == usagePage && active.usage != nil && *active.usage == usage && currentReportID == reportID {
						return true
					}
				}
			}
			localUsages = localUsages[:0]
		}
	}
	return false
}
