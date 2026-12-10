// Copyright 2021 The Casdoor Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package xlsx

import "github.com/xuri/excelize/v2"

// ReadXlsxFile returns the rows of the first sheet that has any content, all padded to the same width. The rows are
// read as they are stored, not as the sheet's dimension says: some spreadsheet tools don't update the dimension when
// rows are added, and the rows after it would be lost.
func ReadXlsxFile(path string) ([][]string, error) {
	file, err := excelize.OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	for _, sheet := range file.GetSheetList() {
		rows, err := file.GetRows(sheet)
		if err != nil {
			return nil, err
		}
		if !hasContent(rows) {
			continue
		}

		width := 0
		for _, row := range rows {
			if len(row) > width {
				width = len(row)
			}
		}
		res := make([][]string, len(rows))
		for i, row := range rows {
			res[i] = make([]string, width)
			copy(res[i], row)
		}
		return res, nil
	}

	return [][]string{}, nil
}

func hasContent(rows [][]string) bool {
	for _, row := range rows {
		for _, cell := range row {
			if cell != "" {
				return true
			}
		}
	}
	return false
}
